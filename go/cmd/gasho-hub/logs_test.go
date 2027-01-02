// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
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
	_ "time/tzdata" // Windows has none of its own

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

// What turns the direction of a text would show a line as another than it is; --json has the line as it is in the file.
func TestALineHasNothingThatTurnsItsDirection(t *testing.T) {
	const turn = "\u061c\u200e\u200f\u202a\u202b\u202c\u202d\u202e\u2066\u2067\u2068\u2069"
	// Their neighbours are as they are.
	const others = "\u061b\u200b\u200d\u2010\u2029\u202f\u2065\u206a"
	home := t.TempDir()
	line := `{"at":"2026-01-02T12:00:00.000Z","level":"info","from":"x` + turn + `","text":"a` + turn + "b" + others + `"}` + "\n"
	putLog(t, home, "20260102-000.jsonl", line)
	hidden := strings.Repeat("\ufffd", 12)
	if got, want := said(t, home, nil), "2026-01-02 12:00:00.000 info x"+hidden+": a"+hidden+"b"+others; !slices.Equal(got, []string{want}) {
		t.Errorf("%q, want %q", got, want)
	}
	if got := said(t, home, []string{"--json"}); !slices.Equal(got, []string{strings.TrimSuffix(line, "\n")}) {
		t.Errorf("--json: %q", got)
	}
}

// in has the clocks be those of a place, for a test.
func in(t *testing.T, place string) {
	t.Helper()
	zone, err := time.LoadLocation(place)
	if err != nil {
		t.Fatal(err)
	}
	before := time.Local
	time.Local = zone
	t.Cleanup(func() { time.Local = before })
}

// wantTimes is that --since or --until (name) take each text for the time, in UTC; none when it is "".
func wantTimes(t *testing.T, name string, want map[string]string) {
	t.Helper()
	for text, at := range want {
		asked, err := logsArgs([]string{name, text})
		got := asked.query.Since
		if name == "--until" {
			got = asked.query.Until
		}
		if at == "" {
			if err == nil {
				t.Errorf("%s %q is taken for %v", name, text, got.UTC())
			}
		} else if err != nil || got.UTC().Format("2006-01-02T15:04:05.000Z") != at {
			t.Errorf("%s %q: %v %v, want %s", name, text, got.UTC(), err, at)
		}
	}
}

func TestALocalTimeIsReadInTheFormsOfTheCommands(t *testing.T) {
	in(t, "Asia/Tokyo")
	wantTimes(t, "--since", map[string]string{
		"2027-01-02":               "2027-01-01T15:00:00.000Z",
		"2027-01-02 12:04":         "2027-01-02T03:04:00.000Z",
		"2027-01-02T12:04:05.678":  "2027-01-02T03:04:05.678Z",
		"2027-01-02T03:04:05.678Z": "2027-01-02T03:04:05.678Z",
		"12:04":                    time.Now().Format(time.DateOnly) + "T03:04:00.000Z",
	})
	wantTimes(t, "--until", map[string]string{"2027-01-02": "2027-01-02T15:00:00.000Z", "2027-01-02 00:00": "2027-01-01T15:00:00.000Z"})
}

// A day begins at its first moment where the clocks have no midnight: in Santiago they go from 24:00 of 2026-09-05 to 01:00,
// and in Apia there was no 2011-12-30.
func TestADayBeginsAtItsFirstMoment(t *testing.T) {
	in(t, "America/Santiago")
	wantTimes(t, "--since", map[string]string{
		"2026-09-05": "2026-09-05T04:00:00.000Z", "2026-09-06": "2026-09-06T04:00:00.000Z", "2026-09-07": "2026-09-07T03:00:00.000Z",
		"2026-09-06 01:00": "2026-09-06T04:00:00.000Z", "2026-09-06 00:00": "", "2026-09-06 00:59:59.999": "",
		// They are set back at midnight, which is shown twice.
		"2026-04-05": "2026-04-05T04:00:00.000Z",
	})
	wantTimes(t, "--until", map[string]string{
		"2026-09-05": "2026-09-06T04:00:00.000Z", "2026-09-06": "2026-09-07T03:00:00.000Z", "2026-09-06 00:30": "",
	})
	in(t, "Pacific/Apia")
	wantTimes(t, "--since", map[string]string{"2011-12-30": "2011-12-30T10:00:00.000Z", "2011-12-31": "2011-12-30T10:00:00.000Z"})
}

// Of a time that the clocks show twice, the wider is taken, and one that they skip is none: in New York they go from 02:00 to
// 03:00 on 2027-03-14, and from 02:00 back to 01:00 on 2027-11-07.
func TestATimeSkippedIsNoneAndOneShownTwiceIsTheWider(t *testing.T) {
	in(t, "America/New_York")
	for name, twice := range map[string]string{"--since": "2027-11-07T05:30:00.000Z", "--until": "2027-11-07T06:30:00.000Z"} {
		wantTimes(t, name, map[string]string{
			"2027-03-14 01:59:59.999": "2027-03-14T06:59:59.999Z", "2027-03-14 03:00": "2027-03-14T07:00:00.000Z",
			"2027-03-14 02:00": "", "2027-03-14 02:30": "", "2027-03-14T02:59:59.999": "",
			"2027-11-07 01:30": twice,
			"2027-11-07 00:59": "2027-11-07T04:59:00.000Z", "2027-11-07 02:00": "2027-11-07T07:00:00.000Z",
		})
	}
}

// What of the log cannot be read is told of in a line; when that is all there is, it has failed.
func TestLogsTellsOfFilesThatCannotBeRead(t *testing.T) {
	line := logged("2026-01-02T12:00:00.000Z", "info", "x", "one")
	// Cut in its middle: its first lines can be read, or none.
	var long strings.Builder
	for i := range 20000 {
		long.WriteString(logged("2026-01-01T12:00:00.000Z", "info", "x", fmt.Sprintf("%d %x", i, sha256.Sum256(fmt.Append(nil, i)))))
	}
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	_, _ = io.WriteString(z, long.String())
	_ = z.Close()
	half, none := b.String()[:b.Len()/2], b.String()[:5]
	for name, c := range map[string]struct {
		files map[string]string
		args  []string
		code  int
		lines int
		// tells is what of the log it tells of: "" when it says nothing.
		tells string
	}{
		"all read":              {map[string]string{"20260102-000.jsonl": line}, nil, 0, 1, ""},
		"one not":               {map[string]string{"20260102-000.jsonl": line, "20260101-000.jsonl.gz": none}, nil, 0, 1, "20260101-000"},
		"two not":               {map[string]string{"20260102-000.jsonl": line, "20260101-000.jsonl.gz": none, "20260101-001.jsonl.gz": none}, nil, 0, 1, "20260101-001"},
		"some of one":           {map[string]string{"20260101-000.jsonl.gz": half}, nil, 0, 200, "20260101-000"},
		"not looked at":         {map[string]string{"20260102-000.jsonl": line, "20260101-000.jsonl.gz": none}, []string{"--limit", "1"}, 0, 1, ""},
		"none":                  {map[string]string{"20260101-000.jsonl.gz": none}, nil, 1, 0, "20260101-000"},
		"none of two":           {map[string]string{"20260101-000.jsonl.gz": none, "20260101-001.jsonl.gz": none}, []string{"--json"}, 1, 0, "20260101-001"},
		"one not and one empty": {map[string]string{"20260102-000.jsonl": "", "20260101-000.jsonl.gz": none}, nil, 0, 0, "20260101-000"},
	} {
		home := t.TempDir()
		dir := filepath.Join(home, "logs")
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		for file, content := range c.files {
			// As it is, which putLog would compress.
			if err := os.WriteFile(filepath.Join(dir, file), []byte(content), 0o600); err != nil {
				t.Fatal(err)
			}
		}
		out, errs, code := logsOf(t, home, c.args)
		told := strings.Count(errs, "cannot read")
		if code != c.code || strings.Count(out, "\n") != c.lines || told != min(len(c.tells), 1) || !strings.Contains(errs, c.tells) {
			t.Errorf("%s: %d, %d lines, %q", name, code, strings.Count(out, "\n"), errs)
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
