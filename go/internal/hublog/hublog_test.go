// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"errors"
	"log/slog"
	"path/filepath"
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

// crash runs f in a goroutine as Go does, but takes its panic: what it was.
func crash(f func()) (value any) {
	done := make(chan struct{})
	go func() {
		defer close(done)
		defer func() { value = recover() }()
		defer Crash()
		f()
	}()
	<-done
	return value
}

// Condition 7: a panic is written with its place and why, and goes on.
func TestAPanicIsWrittenWithItsPlaceAndGoesOn(t *testing.T) {
	_, lines := logged(t, false)
	if v := crash(func() { panic("boom token=abc") }); v != "boom token=abc" {
		t.Fatalf("it went on as %v", v)
	}
	var m map[string]int
	if v := crash(func() { m["x"] = 1 }); v == nil {
		t.Fatal("it did not go on")
	}
	if v := crash(func() {}); v != nil {
		t.Fatal(v)
	}
	got := lines()
	if len(got) != 2 {
		t.Fatalf("%+v", got)
	}
	for i, why := range []string{"boom token=…", "assignment to entry in nil map"} {
		if l := got[i]; l.Level != LevelError || l.From != "panic" || !strings.Contains(l.Text, why) || !strings.Contains(l.Text, "hublog_test.go:") {
			t.Errorf("%+v", l)
		}
	}
}

// It does not wait for a log that another goroutine is stuck in.
func TestAPanicDoesNotWaitForTheLog(t *testing.T) {
	_, lines := logged(t, false)
	Log("before")
	f := current()
	f.mu.Lock()
	done := make(chan any, 1)
	go func() { done <- crash(func() { panic("boom") }) }()
	select {
	case <-done:
		f.mu.Unlock()
	case <-time.After(10 * time.Second):
		f.mu.Unlock()
		t.Fatal("it waits")
	}
	if got := lines(); len(got) != 2 || got[1].From != "panic" || !strings.Contains(got[1].Text, "boom") {
		t.Fatalf("%+v", got)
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
		{"windows", "LOCALAPPDATA=/u/Local", "/u/Local/gasho/logs/gasho-hub"},
		{"windows", "HOME=/home/u", ""},
	} {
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
