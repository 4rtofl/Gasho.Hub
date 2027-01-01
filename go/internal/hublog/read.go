// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
)

// Cursor is a place in the log: before the byte offset of a segment, unzipped. As a segment keeps its name and is only
// added to, it stays the same place while the log is written to and tidied.
type Cursor struct {
	segmentName
	offset int64
}

func (c Cursor) String() string { return fmt.Sprintf("%s:%d", c.segmentName, c.offset) }

// ParseCursor reads a cursor as String writes it.
func ParseCursor(s string) (Cursor, error) {
	name, offset, _ := strings.Cut(s, ":")
	n, ok := parseSegmentName(name)
	at, err := strconv.ParseInt(offset, 10, 64)
	c := Cursor{n, at}
	if !ok || err != nil || at < 0 || c.String() != s {
		return Cursor{}, fmt.Errorf("not a place in the log: %q", s)
	}
	return c, nil
}

func (c Cursor) before(o Cursor) bool {
	if by := c.compare(o.segmentName); by != 0 {
		return by < 0
	}
	return c.offset < o.offset
}

// Query is what to read of the log: the newest lines, or those before a cursor.
type Query struct {
	Before *Cursor
	// Limit is the most lines of a page: 200 when 0.
	Limit int
	// Since and Until are the times of the lines, Until not included; none when zero.
	Since, Until time.Time
	// MinLevel is the least grave level: any when 0.
	MinLevel Level
	// Contains is a part of a line's text or source, its ASCII letters of either case.
	Contains string
	// ScanBytes is how much of the log a page looks through, at most (8 MiB when 0), and TextBytes how long the texts
	// it gives are together (1 MiB when 0). A page looks through one line at least, and gives it however long.
	ScanBytes, TextBytes int64
}

// Page is some lines of the log, the newest first.
type Page struct {
	Lines []Line
	// Next is where to go on from, to older lines: nil when there are none. A page may have a Next and no lines, when
	// what it looked through had none that the query asks for.
	Next *Cursor
	// Skipped is how many lines could not be read (cut short as gasho-hub was killed, or the disk was full).
	Skipped int
}

// Reader reads the log of a folder, while it is written to too. It is for one goroutine at a time.
type Reader struct {
	dir string
	// The segment unzipped last, for the pages after it.
	kept segmentName
	data []byte
}

// NewReader reads the log of dir.
func NewReader(dir string) *Reader { return &Reader{dir: dir} }

// Page reads a page. A folder that is not there has no lines.
func (r *Reader) Page(q Query) (Page, error) {
	q.Limit = max(orElse(q.Limit, 200), 1)
	q.ScanBytes = orElse(q.ScanBytes, 8<<20)
	q.TextBytes = orElse(q.TextBytes, 1<<20)
	q.Contains = lowerASCII(q.Contains)
	var page Page
	found, err := segmentsOf(r.dir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			err = nil
		}
		return page, err
	}
	if !q.Since.IsZero() {
		// A line's time is never past the day of its segment (ready), so those of the days before have none.
		since := dayOf(q.Since)
		found = slices.DeleteFunc(found, func(s segmentFiles) bool { return s.day < since })
	}
	var scanned, given int64
	for i, s := range slices.Backward(found) {
		if q.Before != nil && s.compare(q.Before.segmentName) > 0 {
			continue
		}
		data, err := r.read(s.segmentName)
		if errors.Is(err, fs.ErrNotExist) {
			// It went meanwhile: on to the ones before.
			continue
		}
		if err != nil {
			return page, err
		}
		if q.Before != nil && s.segmentName == q.Before.segmentName {
			data = data[:min(q.Before.offset, int64(len(data)))]
		}
		// What follows the last line end is being written, or was cut short.
		end := bytes.LastIndexByte(data, '\n') + 1
		for end > 0 {
			start := bytes.LastIndexByte(data[:end-1], '\n') + 1
			if text := data[start : end-1]; len(text) > 0 {
				line, at, ok := parseLine(text)
				if !ok {
					page.Skipped++
				} else if q.takes(line, at) {
					if size := int64(len(line.Text)); len(page.Lines) > 0 && given+size > q.TextBytes {
						page.Next = &Cursor{s.segmentName, int64(end)}
						return page, nil
					} else {
						given += size
					}
					page.Lines = append(page.Lines, line)
				}
			}
			scanned += int64(end - start)
			end = start
			if len(page.Lines) >= q.Limit || scanned >= q.ScanBytes {
				if end > 0 || i > 0 {
					page.Next = &Cursor{s.segmentName, int64(end)}
				}
				return page, nil
			}
		}
	}
	return page, nil
}

func parseLine(data []byte) (Line, time.Time, bool) {
	var l Line
	if err := json.Unmarshal(data, &l); err != nil || l.Level == 0 {
		return l, time.Time{}, false
	}
	at, err := time.Parse(time.RFC3339, l.At)
	return l, at, err == nil
}

func (q *Query) takes(l Line, at time.Time) bool {
	return (q.MinLevel == 0 || l.Level <= q.MinLevel) &&
		(q.Since.IsZero() || !at.Before(q.Since)) &&
		(q.Until.IsZero() || at.Before(q.Until)) &&
		(q.Contains == "" || strings.Contains(lowerASCII(l.Text), q.Contains) || strings.Contains(lowerASCII(l.From), q.Contains))
}

// lowerASCII is s with its ASCII letters in lower case, and the rest as it is (as the apps in other languages do).
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// read is a segment, unzipped. The plain file goes only once the compressed one is there, so one of the two is.
func (r *Reader) read(name segmentName) ([]byte, error) {
	if r.data != nil && r.kept == name {
		return r.data, nil
	}
	path := filepath.Join(r.dir, name.file())
	data, err := os.ReadFile(path)
	if !errors.Is(err, fs.ErrNotExist) {
		return data, err
	}
	file, err := os.Open(path + ".gz")
	if err != nil {
		return nil, err
	}
	defer file.Close()
	// One that is damaged is read as far as it can be.
	if z, err := gzip.NewReader(file); err == nil {
		data, _ = io.ReadAll(z)
	}
	r.kept, r.data = name, data
	return data, nil
}
