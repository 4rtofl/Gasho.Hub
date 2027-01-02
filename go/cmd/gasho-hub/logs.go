// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bufio"
	"fmt"
	"io"
	"os"
	"os/signal"
	"regexp"
	"slices"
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
	r := hublog.NewReader(dir)
	n, err := asked.write(r, out)
	if err == nil {
		err = out.Flush()
	}
	switch {
	case sys.NobodyReads(err):
		return 0
	case err != nil:
		fmt.Fprintf(os.Stderr, "gasho-hub logs: %v\n", err)
		return 1
	}
	if n == 0 {
		if any, err := r.Page(hublog.Query{Limit: 1}); err == nil && len(any.Lines) == 0 && any.Next == nil {
			fmt.Fprintf(os.Stderr, "there is no log in %s\n", dir)
		} else {
			fmt.Fprintf(os.Stderr, "the log in %s has no line that is asked for\n", dir)
		}
	}
	return 0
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
			asked.query.Since, _, err = localTime(value)
		case "--until":
			var day bool
			if asked.query.Until, day, err = localTime(value); day {
				asked.query.Until = asked.query.Until.AddDate(0, 0, 1)
			}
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

// localTime is a day (its start) or a time in this machine's time zone, of today when it has no day; one in
// UTC as the files have it (2027-01-02T03:04:05.678Z) is taken as it is.
func localTime(s string) (at time.Time, day bool, err error) {
	wrong := fmt.Errorf("neither a day nor a time: %q (2027-01-02, \"2027-01-02 12:04:05\" or 12:04)", s)
	if at, err = time.Parse(time.RFC3339, s); err == nil && at.UTC().Format("2006-01-02T15:04:05.000Z") == s {
		return at, false, nil
	}
	m := timeForm.FindStringSubmatch(s)
	if m == nil || s == "" || strings.HasSuffix(s, " ") || strings.HasSuffix(s, "T") {
		return at, false, wrong
	}
	date, clock, seconds := m[1], m[2], m[3]
	if date == "" {
		date = time.Now().Format(time.DateOnly)
	}
	if day = clock == ""; day {
		clock = "00:00"
	}
	if seconds == "" {
		seconds = ":00"
	}
	if at, err = time.ParseInLocation("2006-01-02T15:04:05", date+"T"+clock+seconds, time.Local); err != nil {
		return at, day, wrong
	}
	return at, day, nil
}

// write writes the lines, the newest last, and says how many. The log is read from its end, a page at a time, and may be
// far larger than what is to be in memory: where the pages are is found first, and then each is read again, from the
// oldest on. Pages before a place stay the same while the log is written to; the first, from its end, is kept.
func (a logsAsked) write(r *hublog.Reader, out io.Writer) (n int, err error) {
	var newest hublog.Page
	var older []hublog.Query
	q := a.query
	q.Raw = a.json
	for found := 0; ; {
		q.Limit = logsPage
		if a.limit > 0 {
			q.Limit = min(logsPage, a.limit-found)
		}
		page, err := r.Page(q)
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
		page, err := r.Page(q)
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
// after the first are set in, and what a terminal acts on is not written.
func lineText(l hublog.Line) string {
	// A page has no line without a time.
	at, _ := time.Parse(time.RFC3339, l.At)
	shown := func(s string, keep string) string {
		return strings.Map(func(r rune) rune {
			if unicode.IsControl(r) && !strings.ContainsRune(keep, r) {
				return utf8.RuneError
			}
			return r
		}, s)
	}
	text := strings.ReplaceAll(shown(strings.ReplaceAll(l.Text, "\r\n", "\n"), "\n\t"), "\n", "\n    ")
	return fmt.Sprintf("%s %s %s: %s", at.Local().Format("2006-01-02 15:04:05.000"), l.Level, shown(l.From, "\t"), text)
}
