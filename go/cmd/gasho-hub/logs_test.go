// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// `gasho-hub logs` (4rtofl/Gasho.Hub#467): what is left of the run log, the newest line last, in the form of
// `gasho-daemon logs` and `gasho-senju logs`. The folders are the test's own.

func logged(at, level, from, text string) string {
	return fmt.Sprintf(`{"at":%q,"level":%q,"from":%q,"text":%q}`, at, level, from, text) + "\n"
}

func putLog(t *testing.T, home, name, text string) {
	t.Helper()
	dir := filepath.Join(home, "logs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	data := []byte(text)
	if strings.HasSuffix(name, ".gz") {
		var b bytes.Buffer
		z := gzip.NewWriter(&b)
		_, _ = z.Write(data)
		_ = z.Close()
		data = b.Bytes()
	}
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

// twoDays is a home with two days of a log, the first compressed.
func twoDays(t *testing.T) string {
	t.Helper()
	home := t.TempDir()
	putLog(t, home, "20260101-000.jsonl.gz", logged("2026-01-01T10:00:00.001Z", "info", "serve", "one")+
		logged("2026-01-01T12:00:00.002Z", "error", "app", "two"))
	putLog(t, home, "20260102-000.jsonl", logged("2026-01-02T03:04:05.678Z", "warn", "relay", "三つめ")+
		logged("2026-01-02T12:00:00.000Z", "info", "Wayland", "<four>"))
	return home
}

// logsOf runs `gasho-hub logs` with args (none of them with a space, but for the times) in a home.
func logsOf(t *testing.T, home string, args []string, env ...string) (stdout, stderr string, code int) {
	t.Helper()
	p := newHubProcess(t, home, "logs", append([]string{"TZ=UTC0", asArgs + "=" + strings.Join(args, "\n")}, env...)...)
	var out, errs bytes.Buffer
	p.Stdout, p.Stderr = &out, &errs
	_ = p.Run()
	return out.String(), errs.String(), p.ProcessState.ExitCode()
}

// said is the lines it writes, when it has nothing else to say.
func said(t *testing.T, home string, args []string, env ...string) []string {
	t.Helper()
	out, errs, code := logsOf(t, home, args, env...)
	if code != 0 || errs != "" {
		t.Fatalf("%q: %d %s", args, code, errs)
	}
	return slices.Collect(func(yield func(string) bool) {
		for l := range strings.Lines(out) {
			if !yield(strings.TrimSuffix(l, "\n")) {
				return
			}
		}
	})
}

// ends is the texts of the lines written, which end them.
func ends(lines []string) string {
	var out []string
	for _, l := range lines {
		out = append(out, l[strings.LastIndex(l, ": ")+2:])
	}
	return strings.Join(out, " ")
}

// Condition 7.
func TestLogsReadsWhatIsLeftWhileGashoHubDoesNotRun(t *testing.T) {
	home := twoDays(t)
	lines := said(t, home, nil)
	if got := ends(lines); got != "one two 三つめ <four>" {
		t.Fatalf("%q", lines)
	}
	if !regexp.MustCompile(`^\d{4}-\d\d-\d\d \d\d:\d\d:\d\d\.678 warn relay: 三つめ$`).MatchString(lines[2]) {
		t.Errorf("%q", lines[2])
	}
	// Nothing else came of it: no line in the log, no database.
	entries, err := os.ReadDir(home)
	if err != nil || len(entries) != 1 {
		t.Errorf("%v %v", entries, err)
	}
	if entries, err = os.ReadDir(filepath.Join(home, "logs")); err != nil || len(entries) != 2 {
		t.Errorf("%v %v", entries, err)
	}
}

// Condition 7, of what gasho-hub wrote itself: while it runs, and once it has stopped.
func TestLogsReadsTheLogOfTheGashoHubThatRuns(t *testing.T) {
	home := t.TempDir()
	stop := newHubProcess(t, home, "start").serves(t)
	started := func() bool {
		return slices.ContainsFunc(said(t, home, nil), func(l string) bool {
			return strings.Contains(l, " info gasho-hub: gasho-hub "+version.Version+" started ")
		})
	}
	if !started() {
		t.Error("no line of the start while it runs")
	}
	stop()
	if !started() {
		t.Error("no line of the start once it has stopped")
	}
}

// The time zone is the environment's there.
func TestLogsHasTheTimesOfTheMachinesTimeZone(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("Windows has the time zone of the machine, and not TZ")
	}
	home := twoDays(t)
	// A file of a zone, as Go reads no other form of TZ: 9 hours ahead of UTC all the year.
	zone := filepath.Join(t.TempDir(), "JST")
	data := "TZif2" + strings.Repeat("\x00", 15) + "\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00\x01\x00\x00\x00\x04" + "\x00\x00\x7e\x90\x00\x00JST\x00"
	if err := os.WriteFile(zone, []byte(data+data+"\nJST-9\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	tokyo := func(args ...string) []string { return said(t, home, args, "TZ="+zone) }
	if got := tokyo()[2]; got != "2026-01-02 12:04:05.678 warn relay: 三つめ" {
		t.Errorf("%q", got)
	}
	// A day is the machine's, and --until has the whole of it.
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--until", "2026-01-01"}, "one two"},
		{[]string{"--since", "2026-01-02"}, "三つめ <four>"},
		{[]string{"--since", "2026-01-02 12:04:06"}, "<four>"},
		{[]string{"--since=2026-01-02T12:04", "--until=2026-01-02 12:05"}, "三つめ"},
		{[]string{"--until", "2026-01-01T12:00:00.000Z"}, "one"},
	} {
		if got := ends(tokyo(c.args...)); got != c.want {
			t.Errorf("%q: %q, want %q", c.args, got, c.want)
		}
	}
}

func TestLogsWritesWhatIsAskedForAlone(t *testing.T) {
	home := twoDays(t)
	for _, c := range []struct {
		args []string
		want string
	}{
		{[]string{"--level", "warn"}, "two 三つめ"},
		{[]string{"--grep", "wayland"}, "<four>"},
		// The newest of them.
		{[]string{"--limit", "2"}, "三つめ <four>"},
		{[]string{"--limit", "1", "--level", "error"}, "two"},
	} {
		if got := ends(said(t, home, c.args)); got != c.want {
			t.Errorf("%q: %q, want %q", c.args, got, c.want)
		}
	}
	// As it is in the file, with what a later version adds.
	later := `{"at":"2026-01-03T00:00:00.000Z","level":"info","from":"x","text":"<five>","later": [1]}`
	putLog(t, home, "20260103-000.jsonl", later+"\n")
	want := strings.TrimSuffix(logged("2026-01-02T12:00:00.000Z", "info", "Wayland", "<four>"), "\n")
	if got := said(t, home, []string{"--json", "--limit", "2"}); !slices.Equal(got, []string{want, later}) {
		t.Errorf("%q, want %q", got, []string{want, later})
	}
	// It says when there is none.
	if out, errs, code := logsOf(t, home, []string{"--grep", "nowhere"}); code != 0 || out != "" || errs == "" {
		t.Errorf("%d %q %q", code, out, errs)
	}
}

func TestLogsWritesTheNewest200LinesUnlessAllAreAskedFor(t *testing.T) {
	home := t.TempDir()
	var text strings.Builder
	for i := range 3000 {
		text.WriteString(logged("2026-01-02T12:00:00.000Z", "info", "relay", fmt.Sprintf("line-%d", i)))
	}
	putLog(t, home, "20260102-000.jsonl", text.String())
	for _, c := range []struct {
		args     []string
		n, first int
	}{{nil, 200, 2800}, {[]string{"--limit", "0"}, 3000, 0}, {[]string{"--limit", "1234"}, 1234, 1766}} {
		lines := said(t, home, c.args)
		if len(lines) != c.n {
			t.Fatalf("%q: %d lines", c.args, len(lines))
		}
		for i, l := range lines {
			if !strings.HasSuffix(l, fmt.Sprintf(": line-%d", c.first+i)) {
				t.Fatalf("%q: line %d is %q", c.args, i, l)
			}
		}
	}
}

func TestLogsSaysSoWhereThereIsNoLog(t *testing.T) {
	home := t.TempDir()
	for _, env := range [][]string{nil, {"GASHO_HUB_RUNLOG=off"}} {
		if out, errs, code := logsOf(t, home, nil, env...); code != 0 || out != "" || errs == "" {
			t.Errorf("%v: %d %q %q", env, code, out, errs)
		}
	}
	if _, err := os.Stat(filepath.Join(home, "logs")); !os.IsNotExist(err) {
		t.Errorf("a folder was made: %v", err)
	}
}

func TestLogsTellsOfWhatItDoesNotKnow(t *testing.T) {
	home := twoDays(t)
	for _, args := range [][]string{{"--path", "x"}, {"hub.db"}, {"--level", "loud"}, {"--since", "someday"}, {"--since", "2026-02-30"},
		{"--limit", "-1"}, {"--limit", "many"}, {"--limit"}, {"--json=yes"},
		{"--until", "24:00"}, {"--until", "2027-01-02 1:00"}, {"--until", "12:04:05,6"}, {"--until", "12:04:05.6"}, {"--until", "12:04Z"}, {"--until", "2027-02-29"}, {"--since", ""}, {"--since", "2027-01-02 "}} {
		if out, errs, code := logsOf(t, home, args); code != 1 || out != "" || errs == "" {
			t.Errorf("%q: %d %q %q", args, code, out, errs)
		}
	}
}

// A text of more lines is set in, and what a terminal acts on is not written: as gasho-log's line_text has it.
func TestALineIsForAPersonToRead(t *testing.T) {
	for text, want := range map[string]string{
		"a\nb\r\n\nc":                "a\n    b\n    \n    c",
		"a\ttab and あ":               "a\ttab and あ",
		"\x1b[31mred\a\u009b\rx\x7f": "\ufffd[31mred\ufffd\ufffd\ufffdx\ufffd",
	} {
		got := lineText(hublog.Line{At: "2027-01-02T03:04:05.678Z", Level: hublog.LevelInfo, From: "a\t\n\x1bb", Text: text})
		if _, rest, _ := strings.Cut(got, ".678 "); rest != "info a\t\ufffd\ufffdb: "+want {
			t.Errorf("%q: %q", text, got)
		}
	}
}

func TestALocalTimeIsReadInTheFormsOfTheCommands(t *testing.T) {
	now := time.Now()
	for s, want := range map[string]time.Time{
		"2027-01-02":               time.Date(2027, 1, 2, 0, 0, 0, 0, time.Local),
		"2027-01-02 12:04":         time.Date(2027, 1, 2, 12, 4, 0, 0, time.Local),
		"2027-01-02T12:04:05.678":  time.Date(2027, 1, 2, 12, 4, 5, 678e6, time.Local),
		"2027-01-02T03:04:05.678Z": time.Date(2027, 1, 2, 3, 4, 5, 678e6, time.UTC),
		"12:04":                    time.Date(now.Year(), now.Month(), now.Day(), 12, 4, 0, 0, time.Local),
	} {
		if at, day, err := localTime(s); err != nil || !at.Equal(want) || day != (len(s) == 10) {
			t.Errorf("%q: %v %v %v, want %v", s, at, day, err, want)
		}
	}
}

// As `| head` does.
func TestLogsEndsWellAsItsReaderStops(t *testing.T) {
	home := t.TempDir()
	// More than a pipe holds.
	putLog(t, home, "20260102-000.jsonl", strings.Repeat(logged("2026-01-02T12:00:00.000Z", "info", "relay", strings.Repeat("x", 1000)), 3000))
	p := newHubProcess(t, home, "logs", asArgs+"=--limit\n0")
	out, err := p.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	var errs bytes.Buffer
	p.Stderr = &errs
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	if _, err := io.ReadFull(out, make([]byte, 100)); err != nil {
		t.Fatal(err)
	}
	out.Close()
	if err := p.Wait(); err != nil || errs.Len() > 0 {
		t.Errorf("%v %s", err, &errs)
	}
}
