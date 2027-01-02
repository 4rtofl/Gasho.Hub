// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"errors"
	"io"
	"log/slog"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestTheHandlerWritesOnlyWhatGoesWrongInGashoHubsForm(t *testing.T) {
	var out bytes.Buffer
	log := slog.New(NewHandler(&out)).With("timer", "prune")
	log.Info("timer ran")
	log.Warn("timer cut short", "error", errors.New("shutting down"))
	log.Error("timer failed", "error", errors.New("disk full"))
	want := "[gasho-hub] timer cut short timer=prune error=shutting down\n" +
		"[gasho-hub] timer failed timer=prune error=disk full\n"
	if out.String() != want {
		t.Fatalf("got %q, want %q", out.String(), want)
	}
}

// logged has Log and the rest write to a file of its own and to a buffer in the place of standard error, which is a
// plain file when quiet is set; lines reads the file's.
func logged(t *testing.T, quiet bool) (stderr *bytes.Buffer, lines func() []Line) {
	t.Helper()
	dir := t.TempDir()
	f := Open(Options{Dir: dir, Sweep: SweepOff})
	stderr = &bytes.Buffer{}
	restore, unuse := WriteTo(stderr), Use(f, quiet)
	t.Cleanup(func() {
		unuse()
		restore()
		f.Close()
	})
	return stderr, func() []Line {
		page, err := NewReader(dir).Page(Query{Limit: 100})
		if err != nil {
			t.Fatal(err)
		}
		slices.Reverse(page.Lines)
		return page.Lines
	}
}

func TestLinesGoToTheFileWithTheirSourceAndToStandardError(t *testing.T) {
	stderr, lines := logged(t, false)
	Logf("one %d", 1)
	Warnf("two token=%s", "abc")
	Errorf("three")
	Slog().Error("timer failed", "timer", "prune")
	Slog().Info("timer ran")
	Local("what a plugin said")
	want := []Line{{Level: LevelInfo, Text: "one 1"}, {Level: LevelWarn, Text: "two token=…"}, {Level: LevelError, Text: "three"},
		{Level: LevelError, Text: "timer failed timer=prune"}}
	got := lines()
	if len(got) != len(want) {
		t.Fatalf("%+v", got)
	}
	for i, l := range got {
		if l.Level != want[i].Level || l.Text != want[i].Text || l.From != "hublog" || l.At == "" {
			t.Errorf("%d: %+v", i, l)
		}
	}
	if out := "[gasho-hub] one 1\n[gasho-hub] two token=…\n[gasho-hub] three\n[gasho-hub] timer failed timer=prune\n[gasho-hub] what a plugin said\n"; stderr.String() != out {
		t.Errorf("standard error: %q", stderr)
	}
}

// Standard error that is a plain file (launchd's) is given the start and what fails only.
func TestAPlainFileIsGivenTheStartAndTheFailuresOnly(t *testing.T) {
	stderr, lines := logged(t, true)
	Start("gasho-hub 1.2.3 started")
	Log("a browser connected")
	Local("what a plugin said")
	Warnf("cannot")
	Errorf("failed")
	if len(lines()) != 4 {
		t.Errorf("%+v", lines())
	}
	if out := "[gasho-hub] gasho-hub 1.2.3 started\n[gasho-hub] cannot\n[gasho-hub] failed\n"; stderr.String() != out {
		t.Errorf("standard error: %q", stderr)
	}
}

// What repeats is said at first, then once in a while with how many more there were.
func TestWhatRepeatsIsSaidOnceInAWhile(t *testing.T) {
	_, lines := logged(t, false)
	for range 50 {
		Seldomf("a", "refused %s", "a")
	}
	Seldomf("b", "refused b")
	if got := lines(); len(got) != 2 || got[0].Text != "refused a" || got[1].Text != "refused b" {
		t.Fatalf("%+v", got)
	}
	seldomMu.Lock()
	seldomSaid["a"].at = time.Now().Add(-2 * seldomEvery)
	seldomMu.Unlock()
	Seldomf("a", "refused a")
	if got := lines(); len(got) != 3 || got[2].Text != "refused a (49 more times before)" {
		t.Fatalf("%+v", got)
	}
}

// crashAs is set for a process of this test that is to panic: how.
const crashAs = "HUBLOG_TEST_CRASH"

func TestMain(m *testing.M) {
	how := os.Getenv(crashAs)
	if how == "" {
		os.Exit(m.Run())
	}
	end := Begin()
	Log("before")
	f := current()
	panics := func() {
		panic("boom token=not-to-be-read for WXYZ-2345 at https://example.com/a(b)/x?session=not-to-be-read")
	}
	switch how {
	case "value":
	case "runtime":
		panics = func() {
			var none map[string]int
			none["token=not-to-be-read"]++
		}
	case "log held":
		f.mu.Lock()
	case "standard error held":
		Go(func() {
			for {
				Local(strings.Repeat("x", 4000))
			}
		})
		time.Sleep(time.Second)
	case "start":
		defer end()
		defer Crash()
		f.tidying.Add(1)
		panics()
	}
	Go(panics)
	select {}
}

// crashed runs a process that panics so: what it says on standard error (nothing, when nobody reads it) and its log.
func crashed(t *testing.T, how string, read bool) (stderr string, lines []Line) {
	t.Helper()
	dir := t.TempDir()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	defer r.Close()
	p := exec.Command(os.Args[0])
	p.Env = append(os.Environ(), crashAs+"="+how, "GASHO_HUB_RUNLOG="+dir)
	p.Stderr = w
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	w.Close()
	said := make(chan string, 1)
	if read {
		go func() {
			data, _ := io.ReadAll(r)
			said <- string(data)
		}()
	} else {
		said <- ""
	}
	ended := make(chan error, 1)
	go func() { ended <- p.Wait() }()
	select {
	case <-ended:
	case <-time.After(20 * time.Second):
		_ = p.Process.Kill()
		<-ended
		t.Error("it does not end")
	}
	end := time.Now()
	// As a panic ends a program of Go: the service starts it again.
	if code := p.ProcessState.ExitCode(); code != 2 {
		t.Errorf("it ended with %d", code)
	}
	page, err := NewReader(dir).Page(Query{Limit: 100})
	if err != nil {
		t.Fatal(err)
	}
	slices.Reverse(page.Lines)
	// It is as long as that from the panic to its end, by the time of its line.
	if n := len(page.Lines); n > 0 {
		at, err := time.Parse(time.RFC3339, page.Lines[n-1].At)
		took := end.Sub(at)
		if err != nil || read && took > time.Second || !read && (took < 1500*time.Millisecond || took > 3*time.Second) {
			t.Errorf("it ended %v after the panic (%v)", took, err)
		}
	}
	return <-said, page.Lines
}

// Condition 7: a panic ends gasho-hub, as it does a program of Go, once why and where it was are written: to the file and
// to standard error, without what is secret in either.
func TestAPanicIsWrittenWithoutItsSecretsAndEndsGashoHub(t *testing.T) {
	for how, why := range map[string]string{"value": "boom token=… for … at https://example.com/a(b)/x?…", "runtime": "assignment to entry in nil map", "start": "boom"} {
		t.Run(how, func(t *testing.T) {
			stderr, lines := crashed(t, how, true)
			if len(lines) != 2 || lines[1].Level != LevelError || lines[1].From != "panic" {
				t.Fatalf("%+v", lines)
			}
			// A pipe, as journald's and that of what keeps gasho-hub running on Windows, is given every line.
			if !strings.Contains(stderr, "[gasho-hub] before\n") {
				t.Errorf("standard error: %s", stderr)
			}
			for where, text := range map[string]string{"the file": lines[1].Text, "standard error": stderr} {
				if !strings.Contains(text, why) || strings.Contains(text, "not-to-be-read") || strings.Contains(text, "WXYZ") {
					t.Errorf("why, in %s: %s", where, text)
				}
				// The stack: where it was, and who called it, without the arguments.
				if n := strings.Count(text, "hublog_test.go:"); n < 1 || !strings.Contains(text, "hublog.go:") && how != "start" || strings.Contains(text, "0x") {
					t.Errorf("where, in %s: %s", where, text)
				}
			}
		})
	}
}

// It does not wait for a log that another goroutine is stuck in, nor for standard error that nobody reads.
func TestAPanicWaitsForNothing(t *testing.T) {
	for how, read := range map[string]bool{"log held": true, "standard error held": false} {
		t.Run(how, func(t *testing.T) {
			stderr, lines := crashed(t, how, read)
			if len(lines) != 2 || lines[1].From != "panic" || !strings.Contains(lines[1].Text, "boom token=… for …") {
				t.Fatalf("%+v", lines)
			}
			if read && !strings.Contains(stderr, "boom token=… for …") {
				t.Errorf("standard error: %s", stderr)
			}
		})
	}
}

// What net/http says (a request's panic, which it takes) is a line of the log.
func TestWhatNetHTTPSaysIsLogged(t *testing.T) {
	_, lines := logged(t, false)
	log := HTTPErrors()
	log.Print("http: panic serving 127.0.0.1:1: boom\ngoroutine 1 [running]:\nx.go:1")
	log.Print("http: TLS handshake error")
	got := lines()
	if len(got) != 2 || got[0].Level != LevelError || got[0].From != "panic" || !strings.Contains(got[0].Text, "x.go:1") || got[1].Level != LevelWarn || got[1].From != "http" {
		t.Fatalf("%+v", got)
	}
}

func TestTheFolderOfTheLog(t *testing.T) {
	t.Setenv("GASHO_HUB_RUNLOG", "/var/log/hub")
	if got := Dir(); got != "/var/log/hub" {
		t.Errorf("asked for: %q", got)
	}
	t.Setenv("GASHO_HUB_RUNLOG", "off")
	if got := Dir(); got != "" {
		t.Errorf("off: %q", got)
	}
	for _, c := range []struct{ goos, env, want string }{
		{"linux", "HOME=/home/u", "/home/u/.local/state/gasho/logs/gasho-hub"},
		{"linux", "HOME=/home/u XDG_STATE_HOME=/state", "/state/gasho/logs/gasho-hub"},
		{"linux", "HOME=/home/u XDG_STATE_HOME=state", "/home/u/.local/state/gasho/logs/gasho-hub"},
		{"linux", "", ""},
		{"darwin", "HOME=/Users/u XDG_STATE_HOME=/state", "/Users/u/Library/Logs/gasho/gasho-hub"},
		// Where gasho-hub's other files are (package sys).
		{"windows", "LOCALAPPDATA=C:/u/Local", "C:/u/Local/gasho/logs/gasho-hub"},
		{"windows", "USERPROFILE=C:/u", "C:/u/AppData/Local/gasho/logs/gasho-hub"},
		{"windows", "HOME=/home/u", ""},
	} {
		// What an absolute path is, a system knows of its own alone.
		if (c.goos == "windows") != (runtime.GOOS == "windows") {
			continue
		}
		env := map[string]string{}
		for _, pair := range strings.Fields(c.env) {
			name, value, _ := strings.Cut(pair, "=")
			env[name] = value
		}
		if got := filepath.ToSlash(defaultDir(c.goos, func(name string) string { return env[name] })); got != c.want {
			t.Errorf("%s %s: %q, want %q", c.goos, c.env, got, c.want)
		}
	}
}
