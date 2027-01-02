// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"cmp"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const dayForm = "20060102"

// dayOf is the day of a time, in UTC. Days are in order as text.
func dayOf(t time.Time) string { return t.UTC().Format(dayForm) }

// segmentName is the day and the number of a segment.
type segmentName struct {
	day    string
	number int
}

func (n segmentName) String() string { return fmt.Sprintf("%s-%03d", n.day, n.number) }
func (n segmentName) file() string   { return n.String() + ".jsonl" }

func (n segmentName) compare(o segmentName) int {
	return cmp.Or(strings.Compare(n.day, o.day), cmp.Compare(n.number, o.number))
}

var segmentForm = regexp.MustCompile(`^(\d{8})-(\d{3,9})$`)

// parseSegmentName reads a name as String writes it, and nothing else.
func parseSegmentName(s string) (segmentName, bool) {
	m := segmentForm.FindStringSubmatch(s)
	if m == nil {
		return segmentName{}, false
	}
	if _, err := time.Parse(dayForm, m[1]); err != nil {
		return segmentName{}, false
	}
	number, err := strconv.Atoi(m[2])
	n := segmentName{m[1], number}
	return n, err == nil && n.String() == s
}

// segmentFiles is a segment as it is in the folder: written (plain), compressed (zipped), or both while it is being
// compressed, or when that was cut short; the plain one is then the one that counts.
type segmentFiles struct {
	segmentName
	plain, zipped bool
}

// segmentsOf is the segments of a folder, the oldest first. Files with any other name are not the log's.
func segmentsOf(dir string) ([]segmentFiles, error) {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, err
	}
	byName := map[segmentName]segmentFiles{}
	for _, e := range entries {
		base, zipped := strings.CutSuffix(e.Name(), ".jsonl.gz")
		if !zipped {
			var plain bool
			if base, plain = strings.CutSuffix(e.Name(), ".jsonl"); !plain {
				continue
			}
		}
		name, ok := parseSegmentName(base)
		if !ok || !e.Type().IsRegular() {
			continue
		}
		s := byName[name]
		s.segmentName = name
		s.zipped = s.zipped || zipped
		s.plain = s.plain || !zipped
		byName[name] = s
	}
	out := make([]segmentFiles, 0, len(byName))
	for _, s := range byName {
		out = append(out, s)
	}
	slices.SortFunc(out, func(a, b segmentFiles) int { return a.compare(b.segmentName) })
	return out, nil
}

// openPlain opens a file of the log that is there. What is no plain file is taken for not there: a link may lead anywhere,
// and some of what else may have the name would be waited for.
func openPlain(path string, flag int) (*os.File, error) {
	notThere := &fs.PathError{Op: "open", Path: path, Err: fs.ErrNotExist}
	st, err := os.Lstat(path)
	if err != nil {
		return nil, err
	}
	if !st.Mode().IsRegular() {
		return nil, notThere
	}
	var file *os.File
	if flag == os.O_RDONLY {
		file, err = openShared(path)
	} else {
		file, err = os.OpenFile(path, flag|asItIs, 0)
	}
	if err != nil {
		if errors.Is(err, syscall.ELOOP) {
			err = notThere
		}
		return nil, err
	}
	// Another may have taken its place since.
	if st, err = file.Stat(); err == nil && !st.Mode().IsRegular() {
		err = notThere
	}
	if err != nil {
		_ = file.Close()
		return nil, err
	}
	return file, nil
}
