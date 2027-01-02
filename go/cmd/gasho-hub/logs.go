// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bufio"
	"fmt"
	"io"
	"maps"
	"os"
	"os/signal"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"syscall"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// `gasho-hub logs` writes what is left of the run log (docs/logs.md), whether gasho-hub runs or not: the newest lines
// that are asked for, the newest last. `gasho-daemon logs` and `gasho-senju logs` take the same arguments and write the
// same form (4rtofl/Gasho.Epic#2233).

const logsUsage = `usage: gasho-hub logs [--since <day or time>] [--until <day or time>] [--level error|warn|info|debug]
                      [--grep <text>] [--limit <lines>] [--json]
  --since, --until   the lines from a time on, and those before one, in the time zone of this machine: 2027-01-02
                     (with --until, the whole of that day), "2027-01-02 12:04:05", or 12:04 (today)
  --level            the lines at least this bad
  --grep             the lines with this in their text or their source, in any case of its ASCII letters
  --limit            the newest lines, at most this many (200 unless it is said; 0 for all)
  --json             the lines as they are in the files`

const (
	// logsLimit is how many lines are written unless it is said.
	logsLimit = 200
	// logsPage is how many lines are read at a time.
	logsPage = 1000
)

// logsAsked is what the arguments of `gasho-hub logs` ask for; a limit of 0 is none.
type logsAsked struct {
	query hublog.Query
	limit int
	json  bool
}

func logs(args []string) int {
	asked, err := logsArgs(args)
	if err != nil {
		fmt.Fprintf(os.Stderr, "gasho-hub logs: %v\n%s\n", err, logsUsage)
		return 1
	}
	dir := hublog.Dir()
	if dir == "" {
		fmt.Fprintln(os.Stderr, "gasho-hub keeps no log (GASHO_HUB_RUNLOG=off)")
		return 0
	}
	// Who reads may stop (`| head`): the write fails then, and does not end this as a signal does.
	signal.Ignore(syscall.SIGPIPE)
	out := bufio.NewWriterSize(os.Stdout, 64<<10)
	r := logReader{Reader: hublog.NewReader(dir), unread: map[string]error{}}
	n, err := asked.write(&r, out)
	if err == nil {
		err = out.Flush()
	}
	stopped := sys.NobodyReads(err)
	if err != nil && !stopped {
		fmt.Fprintf(os.Stderr, "gasho-hub logs: %v\n", err)
		return 1
	}
	if len(r.unread) > 0 {
		last := slices.Max(slices.Collect(maps.Keys(r.unread)))
		files := "a file"
		if len(r.unread) > 1 {
			files = fmt.Sprintf("%d files", len(r.unread))
		}
		fmt.Fprintf(os.Stderr, "gasho-hub logs: cannot read all of %s of the log in %s: %s: %v\n", files, dir, last, r.unread[last])
		if !r.read {
			return 1
		}
	}
	if n == 0 && !stopped {
		if any, err := r.Page(hublog.Query{Limit: 1}); err == nil && len(any.Lines) == 0 && any.Next == nil {
			fmt.Fprintf(os.Stderr, "there is no log in %s\n", dir)
		} else {
			fmt.Fprintf(os.Stderr, "the log in %s has no line that is asked for\n", dir)
		}
	}
	return 0
}

// logReader is a reader that keeps what of the log could not be read, by the name of the segment, and whether anything
// could be.
type logReader struct {
	*hublog.Reader
	unread map[string]error
	read   bool
}

func (r *logReader) page(q hublog.Query) (hublog.Page, error) {
	page, err := r.Page(q)
	for _, u := range page.Unread {
		r.unread[u.Name] = u.Why
	}
	r.read = r.read || page.Read
	return page, err
}

func logsArgs(args []string) (logsAsked, error) {
	asked := logsAsked{limit: logsLimit}
	for len(args) > 0 {
		name, value, has := strings.Cut(args[0], "=")
		args = args[1:]
		if name == "--json" && !has {
			asked.json = true
			continue
		}
		if !slices.Contains([]string{"--since", "--until", "--level", "--grep", "--limit"}, name) {
			return asked, fmt.Errorf("it does not know %q", name)
		}
		if !has {
			if len(args) == 0 {
				return asked, fmt.Errorf("%s needs a value", name)
			}
			value, args = args[0], args[1:]
		}
		var err error
		switch name {
		case "--since":
			asked.query.Since, err = localTime(value, false)
		case "--until":
			asked.query.Until, err = localTime(value, true)
		case "--level":
			err = asked.query.MinLevel.UnmarshalText([]byte(value))
		case "--grep":
			asked.query.Contains = value
		case "--limit":
			if asked.limit, err = strconv.Atoi(value); err != nil || asked.limit < 0 {
				err = fmt.Errorf("not a number of lines: %q", value)
			}
		}
		if err != nil {
			return asked, fmt.Errorf("%s: %w", name, err)
		}
	}
	return asked, nil
}

// timeForm is a day, a time, or both, as the files have it too. Go alone would read "1:00" and "12:04:05,6".
var timeForm = regexp.MustCompile(`^(?:(\d{4}-\d\d-\d\d)(?:[ T]|$))?(?:(\d\d:\d\d)(:\d\d(?:\.\d{3})?)?)?$`)

// localTime is the time that a text says in this machine's time zone: a day, a time of today, or both; one in UTC as the
// files have it (2027-01-02T03:04:05.678Z) is taken as it is. Of a day alone it is when it begins, or toItsEnd when the
// next one does; of a time that the clocks show twice, as they are set back, the first, or toItsEnd the last.
func localTime(s string, toItsEnd bool) (at time.Time, err error) {
	wrong := fmt.Errorf("neither a day nor a time: %q (2027-01-02, \"2027-01-02 12:04:05\" or 12:04)", s)
	if at, err = time.Parse(time.RFC3339, s); err == nil && at.UTC().Format("2006-01-02T15:04:05.000Z") == s {
		return at, nil
	}
	m := timeForm.FindStringSubmatch(s)
	if m == nil || s == "" || strings.HasSuffix(s, " ") || strings.HasSuffix(s, "T") {
		return at, wrong
	}
	date, clock, seconds := m[1], m[2], m[3]
	if date == "" {
		date = time.Now().Format(time.DateOnly)
	}
	day := clock == ""
	if day {
		clock = "00:00"
	}
	if seconds == "" {
		seconds = ":00"
	}
	wall, err := time.Parse("2006-01-02T15:04:05", date+"T"+clock+seconds)
	if err != nil {
		return at, wrong
	}
	if day {
		if toItsEnd {
			wall = wall.AddDate(0, 0, 1)
		}
		return dayStart(wall), nil
	}
	times := timesOf(wall)
	switch {
	case len(times) == 0:
		return at, fmt.Errorf("a time that the clocks here skip: %q", s)
	case toItsEnd:
		return times[len(times)-1], nil
	default:
		return times[0], nil
	}
}

// What follows has what the clocks show (wall) as the time at which they would in UTC: Go's own time.ParseInLocation takes
// one that they skip for another, and does not say which it takes of two.

// shows is what the clocks show at a time.
func shows(at time.Time) time.Time {
	_, ahead := at.Local().Zone()
	return at.UTC().Add(time.Duration(ahead) * time.Second)
}

// offsets is what the clocks are ahead of UTC some time around wall, the most first. They are less than 16 hours off it
// anywhere.
func offsets(wall time.Time) (all []time.Duration) {
	for h := -16; h <= 16; h++ {
		at := wall.Add(time.Duration(h) * time.Hour)
		if by := shows(at).Sub(at); !slices.Contains(all, by) {
			all = append(all, by)
		}
	}
	slices.Sort(all)
	slices.Reverse(all)
	return all
}

// timesOf is when the clocks show wall, the first time first: none when they skip it, and more when they are set back past
// it.
func timesOf(wall time.Time) (times []time.Time) {
	for _, by := range offsets(wall) {
		if at := wall.Add(-by); shows(at).Equal(wall) {
			times = append(times, at)
		}
	}
	return times
}

// dayStart is when the day begins whose midnight is wall: when the clocks show that first, or are set past it.
func dayStart(wall time.Time) time.Time {
	if times := timesOf(wall); len(times) > 0 {
		return times[0]
	}
	all := offsets(wall)
	// Before the change the clocks show less, and from it on more. It is at a whole second.
	first, last := wall.Add(-all[0]), wall.Add(-all[len(all)-1])
	n := sort.Search(int(last.Sub(first)/time.Second), func(i int) bool {
		return !shows(first.Add(time.Duration(i) * time.Second)).Before(wall)
	})
	return first.Add(time.Duration(n) * time.Second)
}

// write writes the lines, the newest last, and says how many. The log is read from its end, a page at a time, and may be
// far larger than what is to be in memory: where the pages are is found first, and then each is read again, from the
// oldest on. Pages before a place stay the same while the log is written to; the first, from its end, is kept.
func (a logsAsked) write(r *logReader, out io.Writer) (n int, err error) {
	var newest hublog.Page
	var older []hublog.Query
	q := a.query
	q.Raw = a.json
	for found := 0; ; {
		q.Limit = logsPage
		if a.limit > 0 {
			q.Limit = min(logsPage, a.limit-found)
		}
		page, err := r.page(q)
		if err != nil {
			return 0, err
		}
		if q.Before == nil {
			newest = page
		} else if len(page.Lines) > 0 {
			older = append(older, q)
		}
		found += len(page.Lines)
		if page.Next == nil || a.limit > 0 && found >= a.limit {
			break
		}
		q.Before = page.Next
	}
	for _, q := range slices.Backward(older) {
		page, err := r.page(q)
		if err != nil {
			return n, err
		}
		if err := a.writePage(page, out); err != nil {
			return n, err
		}
		n += len(page.Lines)
	}
	return n + len(newest.Lines), a.writePage(newest, out)
}

func (a logsAsked) writePage(page hublog.Page, out io.Writer) error {
	for i, l := range slices.Backward(page.Lines) {
		var line []byte
		if a.json {
			line = append(page.Raw[i], '\n')
		} else {
			line = []byte(lineText(l) + "\n")
		}
		if _, err := out.Write(line); err != nil {
			return err
		}
	}
	return nil
}

// lineText is a line as a person reads it, as gasho-log of Gasho.Daemon writes it (line_text): the lines of its text
// after the first are set in, and what a terminal acts on, or what turns the direction of a text, is not written.
func lineText(l hublog.Line) string {
	// A page has no line without a time.
	at, _ := time.Parse(time.RFC3339, l.At)
	shown := func(s string, keep string) string {
		return strings.Map(func(r rune) rune {
			if (unicode.IsControl(r) || turns(r)) && !strings.ContainsRune(keep, r) {
				return utf8.RuneError
			}
			return r
		}, s)
	}
	text := strings.ReplaceAll(shown(strings.ReplaceAll(l.Text, "\r\n", "\n"), "\n\t"), "\n", "\n    ")
	return fmt.Sprintf("%s %s %s: %s", at.Local().Format("2006-01-02 15:04:05.000"), l.Level, shown(l.From, "\t"), text)
}

// turns says whether a character turns the direction of the text about it, which would show a line as another than it is.
func turns(r rune) bool {
	return r == 0x61c || r == 0x200e || r == 0x200f || r >= 0x202a && r <= 0x202e || r >= 0x2066 && r <= 0x2069
}
