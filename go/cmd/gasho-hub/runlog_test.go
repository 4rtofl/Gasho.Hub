// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package main

import (
	"bytes"
	"encoding/json"
	"io"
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
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

// asHub is set for a process of this test that is to be gasho-hub: the command line it is to run, or "panic" (with
// a value) or "panic-runtime" (of Go's own) for one that opens the log as `start` does, and then panics in a goroutine.
const asHub = "GASHO_HUB_TEST_RUN"

// asArgs is more arguments for that command line, one on each line, which may have spaces.
const asArgs = "GASHO_HUB_TEST_ARGS"

// hostRan names the file in which the gasho-plugin-host of these tests writes that it ran.
const hostRan = "GASHO_HUB_TEST_HOST_RAN"

// pluginSaid is what a plugin says that a person wrote.
const pluginSaid = "来週の面談のことは まだ誰にも言わないで"

// asPluginHost is a gasho-plugin-host that says on standard error what a person wrote, and then runs until gasho-hub
// hangs up.
func asPluginHost() {
	_, _ = os.Stderr.WriteString(pluginSaid + "\n")
	_, marked := os.LookupEnv(keeper.ServiceEnv)
	_ = os.WriteFile(os.Getenv(hostRan), []byte(strconv.FormatBool(marked)), 0o600)
	hub := os.Stdin
	if runtime.GOOS != "windows" {
		hub = os.NewFile(3, "gasho-hub")
	}
	_, _ = io.Copy(io.Discard, hub)
}

func TestMain(m *testing.M) {
	if len(os.Args) > 1 && os.Args[1] == "--cache-dir" {
		asPluginHost()
		os.Exit(0)
	}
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
		args := strings.Fields(command)
		if more := os.Getenv(asArgs); more != "" {
			args = append(args, strings.Split(more, "\n")...)
		}
		os.Exit(run(args))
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
// says on standard error why, once, and what it would have said in the log.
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
	if said, err := os.ReadFile(stderr.Name()); err != nil || !strings.Contains(string(said), "[gasho-hub] stopped\n") || strings.Count(string(said), "[gasho-hub] cannot write the run log: ") != 1 {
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

// withPlugin gives the gasho-hub of p a plugin with a hub part, and the gasho-plugin-host of these tests, which writes
// the file ran once it has said pluginSaid.
func withPlugin(t *testing.T, p *hubProcess) (ran string) {
	t.Helper()
	folder := filepath.Join(p.home, "plugins", "talks")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	for name, text := range map[string]string{
		"gasho-plugin.json": `{"id":"talks","name":"Talks","version":"1.0.0","api":"2.2","wasm":{"api":"2.2","hub":"hub.wasm"}}`,
		"hub.wasm":          "\x00asm\x0d\x00\x01\x00",
	} {
		if err := os.WriteFile(filepath.Join(folder, name), []byte(text), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	ran = filepath.Join(p.home, "host-ran")
	p.Env = append(p.Env, "GASHO_PLUGINS_DIR="+filepath.Dir(folder), "GASHO_PLUGIN_CACHE="+filepath.Join(p.home, "cache"),
		"GASHO_PLUGIN_HOST="+os.Args[0], "GASHO_PLUGIN_HOST_CACHE="+filepath.Join(p.home, "host-cache"), hostRan+"="+ran)
	return ran
}

func waitFor(t *testing.T, file string) string {
	t.Helper()
	for end := time.Now().Add(30 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		if data, err := os.ReadFile(file); err == nil && len(data) > 0 {
			return string(data)
		}
		if time.Now().After(end) {
			t.Fatalf("there is no %s", file)
		}
	}
}

// What a plugin says may be what a person wrote: it is for who looks on, and is kept in no file. What keeps gasho-hub
// running on Windows writes its standard error in one, so it is not said there either, with the run log or without. What
// gasho-hub starts does not take itself for started so.
func TestWhatAPluginSaysIsInNoFile(t *testing.T) {
	for name, off := range map[string]bool{"with the run log": false, "without": true} {
		t.Run(name, func(t *testing.T) {
			home := t.TempDir()
			p := newHubProcess(t, home, "start")
			ran := withPlugin(t, p)
			if off {
				p.Env = append(p.Env, "GASHO_HUB_RUNLOG=off")
			}
			for _, pair := range p.Env {
				name, value, _ := strings.Cut(pair, "=")
				t.Setenv(name, value)
			}
			root := filepath.Join(home, "hub")
			if err := os.Mkdir(root, 0o755); err != nil {
				t.Fatal(err)
			}
			text, err := json.Marshal(keeper.Service{Argv: []string{os.Args[0]}, Cwd: home})
			if err != nil {
				t.Fatal(err)
			}
			file := filepath.Join(root, keeper.ServiceFile)
			if err := os.WriteFile(file, text, 0o600); err != nil {
				t.Fatal(err)
			}
			stop, ended := make(chan struct{}), make(chan error, 1)
			go func() { ended <- keeper.Run(keeper.Options{File: file}, stop) }()
			marked := waitFor(t, ran)
			close(stop)
			if err := <-ended; err != nil {
				t.Error(err)
			}
			if marked != "false" {
				t.Errorf("gasho-plugin-host is given %s", keeper.ServiceEnv)
			}
			said, err := os.ReadFile(filepath.Join(root, keeper.LogFile))
			if err != nil || !strings.Contains(string(said), "gasho-plugin-host started (pid ") {
				t.Errorf("%s: %s %v", keeper.LogFile, said, err)
			}
			if off == (len(linesOf(t, p.logs)) > 0) {
				t.Errorf("the run log: %+v", linesOf(t, p.logs))
			}
			for _, dir := range []string{root, p.logs} {
				entries, _ := os.ReadDir(dir)
				for _, e := range entries {
					if data, err := os.ReadFile(filepath.Join(dir, e.Name())); err != nil || strings.Contains(string(data), pluginSaid) {
						t.Errorf("%s in %s has what a plugin said (%v): %s", e.Name(), dir, err, data)
					}
				}
			}
		})
	}
	// Nor where standard error is a plain file, as launchd's is: the other lines are there, all of them without the run log.
	for name, off := range map[string]bool{"a plain file, with the run log": false, "a plain file, without": true} {
		t.Run(name, func(t *testing.T) {
			p := newHubProcess(t, t.TempDir(), "start")
			ran := withPlugin(t, p)
			if off {
				p.Env = append(p.Env, "GASHO_HUB_RUNLOG=off")
			}
			stderr, err := os.Create(filepath.Join(p.home, "stderr"))
			if err != nil {
				t.Fatal(err)
			}
			defer stderr.Close()
			p.Stderr = stderr
			stop := p.serves(t)
			waitFor(t, ran)
			stop()
			said, err := os.ReadFile(stderr.Name())
			if err != nil || strings.Contains(string(said), pluginSaid) || strings.Contains(string(said), "[gasho-hub] stopped\n") != off {
				t.Errorf("standard error: %s %v", said, err)
			}
		})
	}
	// On a terminal or a pipe (journald's), it is on standard error, and not in the run log.
	t.Run("without what keeps it running", func(t *testing.T) {
		p := newHubProcess(t, t.TempDir(), "start")
		ran := withPlugin(t, p)
		var stderr bytes.Buffer
		p.Stderr = &stderr
		stop := p.serves(t)
		waitFor(t, ran)
		stop()
		if !strings.Contains(stderr.String(), pluginSaid) {
			t.Errorf("standard error: %s", &stderr)
		}
		for _, l := range linesOf(t, p.logs) {
			if strings.Contains(l.Text, pluginSaid) {
				t.Errorf("%+v", l)
			}
		}
	})
}
