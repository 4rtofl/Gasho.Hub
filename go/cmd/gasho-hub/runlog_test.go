// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// asHub is set for a process of this test that is to be gasho-hub: the command line it is to run, or "panic" (with
// a value) or "panic-runtime" (of Go's own) for one that opens the log as `start` does, and then panics in a goroutine.
const asHub = "GASHO_HUB_TEST_RUN"

func TestMain(m *testing.M) {
	switch command := os.Getenv(asHub); command {
	case "":
		os.Exit(m.Run())
	case "panic", "panic-runtime":
		defer hublog.Begin()()
		hublog.Go(func() {
			if command == "panic" {
				panic("token=not-to-be-read")
			}
			var none map[string]int
			none["token=not-to-be-read"]++
		})
		select {}
	default:
		os.Exit(run(strings.Fields(command)))
	}
}

// hubProcess is gasho-hub with a home, a database and a port of its own.
type hubProcess struct {
	*exec.Cmd
	home, logs, url string
}

func newHubProcess(t *testing.T, home, command string, env ...string) *hubProcess {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := strconv.Itoa(l.Addr().(*net.TCPAddr).Port)
	l.Close()
	p := &hubProcess{home: home, logs: filepath.Join(home, "logs"), url: "http://127.0.0.1:" + port}
	p.Cmd = exec.Command(os.Args[0])
	p.Env = append([]string{"PATH=" + os.Getenv("PATH"), asHub + "=" + command, "HOME=" + home, "GASHO_HUB_ENV=off",
		"GASHO_HUB_HOST=127.0.0.1", "GASHO_HUB_PORT=" + port, "GASHO_WEB_PORT=0", "GASHO_DB=" + filepath.Join(home, "hub.db"),
		"GASHO_LATEST_CHECK=off", "GASHO_GH_BIN=/bin/false", "GASHO_HUB_RUNLOG=" + p.logs}, env...)
	if runtime.GOOS == "windows" {
		p.Env = append(p.Env, "USERPROFILE="+home, "LOCALAPPDATA="+filepath.Join(home, "AppData", "Local"), "SYSTEMROOT="+os.Getenv("SYSTEMROOT"), "TEMP="+os.TempDir(), "TMP="+os.TempDir())
	}
	return p
}

// serves starts it, waits until it answers, and has stop end it as its service does.
func (p *hubProcess) serves(t *testing.T) (stop func()) {
	t.Helper()
	if err := p.Start(); err != nil {
		t.Fatal(err)
	}
	ended := make(chan error, 1)
	go func() { ended <- p.Wait() }()
	t.Cleanup(func() { _ = p.Process.Kill() })
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if res, err := http.Get(p.url + "/api/health"); err == nil {
			res.Body.Close()
			break
		}
		if time.Now().After(end) {
			t.Fatal("it does not answer")
		}
	}
	return func() {
		t.Helper()
		if err := sys.TellToEnd(p.Process.Pid); err != nil {
			t.Fatal(err)
		}
		select {
		case err := <-ended:
			if err != nil {
				t.Fatal(err)
			}
		case <-time.After(30 * time.Second):
			t.Fatal("it does not stop")
		}
	}
}

func linesOf(t *testing.T, dir string) []hublog.Line {
	t.Helper()
	page, err := hublog.NewReader(dir).Page(hublog.Query{Limit: 1000})
	if err != nil {
		t.Fatal(err)
	}
	return page.Lines
}

// Condition 1 of 4rtofl/Gasho.Hub#466: `start` leaves a line with the time, the level and the version, and one as it
// stops. Standard error that is a plain file (launchd's) has the start and not the rest.
func TestStartLeavesALineWithItsVersion(t *testing.T) {
	p := newHubProcess(t, t.TempDir(), "start")
	stderr, err := os.Create(filepath.Join(p.home, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	p.Stderr = stderr
	before := time.Now().Add(-time.Second)
	p.serves(t)()
	lines := linesOf(t, p.logs)
	if len(lines) < 3 {
		t.Fatalf("%+v", lines)
	}
	first := lines[len(lines)-1]
	at, err := time.Parse(time.RFC3339, first.At)
	if err != nil || at.Before(before) || at.After(time.Now()) || first.Level != hublog.LevelInfo || !strings.HasPrefix(first.Text, "gasho-hub "+version.Version+" started (pid ") {
		t.Errorf("the first line: %+v %v", first, err)
	}
	// What was under way (the reading of the catalog) may say that it was cut after it.
	if !slices.ContainsFunc(lines, func(l hublog.Line) bool { return l.Text == "stopped" }) {
		t.Errorf("no line of the stop: %+v", lines)
	}
	said, err := os.ReadFile(stderr.Name())
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(said), "gasho-hub "+version.Version+" started") || !strings.Contains(string(said), "gasho-hub "+version.Version+" listening on ") || strings.Contains(string(said), "stopped") {
		t.Errorf("standard error: %s", said)
	}
}

// Condition 5, of the whole of gasho-hub: with a file in the place of the log's folder, it serves all the same, and
// says on standard error what it would have said in the log.
func TestStartServesWhereTheLogCannotBeWritten(t *testing.T) {
	p := newHubProcess(t, t.TempDir(), "start")
	if err := os.WriteFile(p.logs, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	stderr, err := os.Create(filepath.Join(p.home, "stderr"))
	if err != nil {
		t.Fatal(err)
	}
	defer stderr.Close()
	p.Stderr = stderr
	p.serves(t)()
	if said, err := os.ReadFile(stderr.Name()); err != nil || !strings.Contains(string(said), "[gasho-hub] stopped\n") {
		t.Errorf("standard error: %s %v", said, err)
	}
}

// Condition 7: after a panic, and a start again, the log has where and why it was, with its time. It ends as a program of
// Go that panics does, which the service starts again, and what is secret in it is nowhere.
func TestAPanicIsInTheLogOfTheNextStart(t *testing.T) {
	for command, why := range map[string]string{"panic": "token=…", "panic-runtime": "nil map"} {
		t.Run(command, func(t *testing.T) {
			home := t.TempDir()
			p := newHubProcess(t, home, command)
			var stderr bytes.Buffer
			p.Stderr = &stderr
			if err := p.Run(); p.ProcessState.ExitCode() != 2 || !strings.Contains(stderr.String(), why) || strings.Contains(stderr.String(), "not-to-be-read") {
				t.Errorf("%v, and on standard error: %s", err, &stderr)
			}
			newHubProcess(t, home, "start").serves(t)()
			for _, l := range linesOf(t, p.logs) {
				if l.From != "panic" {
					continue
				}
				if _, err := time.Parse(time.RFC3339, l.At); err != nil || l.Level != hublog.LevelError || !strings.Contains(l.Text, why) || !regexp.MustCompile(`runlog_test\.go:\d+`).MatchString(l.Text) || strings.Contains(l.Text, "not-to-be-read") {
					t.Errorf("%+v %v", l, err)
				}
				return
			}
			t.Fatal("no panic in the log")
		})
	}
}

// Condition 10: `pair` prints what it did, and keeps no log.
func TestPairPrintsWhatItDidAndKeepsNoLog(t *testing.T) {
	p := newHubProcess(t, t.TempDir(), "pair --kind machine")
	var stdout, stderr bytes.Buffer
	p.Stdout, p.Stderr = &stdout, &stderr
	if err := p.Run(); err != nil {
		t.Fatalf("%v %s", err, &stderr)
	}
	want := regexp.MustCompile(head + regexp.QuoteMeta("- working server: curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>\n") + "$")
	if !want.MatchString(stdout.String()) || stderr.Len() != 0 {
		t.Errorf("%q %q", &stdout, &stderr)
	}
	if _, err := os.Stat(p.logs); !os.IsNotExist(err) {
		t.Errorf("a log: %v", err)
	}
}
