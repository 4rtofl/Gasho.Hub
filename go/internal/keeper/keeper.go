// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package keeper keeps gasho-hub running on Windows, as systemd does on Linux and launchd on macOS
// (4rtofl/Gasho.Epic#1565): a program without a window (cmd/gasho-hub-service), which Windows starts at the sign-in. It
// starts what the service's file says, has it write in a log, and starts it again when it ends with a failure (an update
// ends with 75); told to end, it has gasho-hub end, and ends. There is one for each folder of gasho-hub's.
package keeper

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// ServiceFile, in gasho-hub's folder (install.Layout's Root), says what to start (Service).
	ServiceFile = "service.json"
	// LogFile, beside it, is what gasho-hub says on its standard error, and its keeper; the one before is LogFile + ".1".
	// The keeper alone writes it, and nothing else: gasho-hub's run log is in a folder of its own (hublog.Dir).
	LogFile = "gasho-hub.log"
	// PidFile, beside it, is held by the keeper that runs, with its process's number in it.
	PidFile = "service.pid"
	// ServiceEnv marks the gasho-hub it starts, with its process's number. gasho-hub takes it away as it starts, so that
	// what it starts has none.
	ServiceEnv = "GASHO_HUB_SERVICE"

	maxLog = 10 << 20
)

// Service is what the service's file says.
type Service struct {
	Argv []string `json:"argv"`
	Cwd  string   `json:"cwd"`
}

// Options are what Run keeps, and how.
type Options struct {
	// File is the service's file.
	File string
	// Again is how long it waits before it starts gasho-hub again (2 s, as the service of Linux).
	Again time.Duration
	// Stopping is how long gasho-hub has to end once told to (20 s).
	Stopping time.Duration
}

// ErrRunning is that there is a keeper already.
var ErrRunning = errors.New("gasho-hub is kept running already")

// Running says whether the keeper of the folder root runs.
func Running(root string) bool { return sys.Held(filepath.Join(root, PidFile)) }

// Pid is the process of the keeper of the folder root; ok is false when none runs.
func Pid(root string) (pid int, ok bool) {
	if !Running(root) {
		return 0, false
	}
	data, err := os.ReadFile(filepath.Join(root, PidFile))
	if err != nil {
		return 0, false
	}
	pid, err = strconv.Atoi(strings.TrimSpace(string(data)))
	return pid, err == nil && pid > 0
}

// Run keeps gasho-hub running until it ends by itself without a failure, or stop is closed.
func Run(o Options, stop <-chan struct{}) error {
	if o.Again == 0 {
		o.Again = 2 * time.Second
	}
	if o.Stopping == 0 {
		o.Stopping = 20 * time.Second
	}
	root := filepath.Dir(o.File)
	held, err := sys.Hold(filepath.Join(root, PidFile))
	if errors.Is(err, sys.ErrHeld) {
		return ErrRunning
	}
	if err != nil {
		return err
	}
	defer held.Close()
	if err := held.Truncate(0); err != nil {
		return err
	}
	if _, err := held.WriteAt([]byte(strconv.Itoa(os.Getpid())+"\n"), 0); err != nil {
		return err
	}
	log := NewLog(filepath.Join(root, LogFile), maxLog)
	defer log.Close()
	// This process has no standard error: what its packages say there, a panic above all, goes to the log too.
	defer hublog.WriteTo(log)()
	defer hublog.Crash()
	secrets := hublog.NewRedactor()
	say := func(format string, a ...any) {
		fmt.Fprintf(log, "%s gasho-hub-service: %s\n", time.Now().Format(time.RFC3339), secrets.Redact(fmt.Sprintf(format, a...)))
	}
	for {
		code, err := once(o, root, log, stop)
		select {
		case <-stop:
			say("told to end; gasho-hub ended")
			return nil
		default:
		}
		switch {
		case err != nil:
			say("could not run gasho-hub: %v", err)
		case code == 0:
			say("gasho-hub ended")
			return nil
		default:
			say("gasho-hub ended with %d; starting it again", code)
		}
		select {
		case <-stop:
			return nil
		case <-time.After(o.Again):
		}
	}
}

// once starts what the service's file says now, and waits until it ends: with its code.
func once(o Options, root string, log io.Writer, stop <-chan struct{}) (int, error) {
	data, err := os.ReadFile(o.File)
	if err != nil {
		return 0, err
	}
	var s Service
	if err := json.Unmarshal(data, &s); err != nil {
		return 0, fmt.Errorf("%s: %w", o.File, err)
	}
	if len(s.Argv) == 0 {
		return 0, fmt.Errorf("%s says nothing to run", o.File)
	}
	c := exec.Command(s.Argv[0], s.Argv[1:]...)
	c.Dir = s.Cwd
	c.Env = append(os.Environ(), install.LauncherEnv+"=1", "GASHO_HUB_HOME="+root, ServiceEnv+"="+strconv.Itoa(os.Getpid()))
	c.Stdout, c.Stderr = log, log
	// What it leaves running may hold its output.
	c.WaitDelay = 5 * time.Second
	group, err := sys.StartGroup(c)
	if err != nil {
		return 0, err
	}
	defer group.Close()
	ended := make(chan struct{})
	hublog.Go(func() {
		select {
		case <-ended:
			return
		case <-stop:
		}
		until := time.Now().Add(o.Stopping)
		// One that only starts does not wait to be told yet.
		for told := false; time.Now().Before(until); {
			told = told || sys.TellToEnd(c.Process.Pid) == nil
			select {
			case <-ended:
				return
			case <-time.After(100 * time.Millisecond):
			}
		}
		group.Kill()
	})
	err = c.Wait()
	close(ended)
	if _, exited := errors.AsType[*exec.ExitError](err); err != nil && !exited && !errors.Is(err, exec.ErrWaitDelay) {
		return 0, err
	}
	return c.ProcessState.ExitCode(), nil
}

// Log is a file that is put aside (as <file>.1, in place of the one before) when it would be longer than max.
type Log struct {
	mu   sync.Mutex
	path string
	max  int64
	file *os.File
	size int64
}

// NewLog is the log in the file path; it is opened at the first write.
func NewLog(path string, max int64) *Log { return &Log{path: path, max: max} }

func (l *Log) open() error {
	if err := sys.OwnFiles(l.path); err != nil {
		return err
	}
	f, err := os.OpenFile(l.path, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o600)
	if err != nil {
		return err
	}
	l.file, l.size = f, 0
	if st, err := f.Stat(); err == nil {
		l.size = st.Size()
	}
	return nil
}

// Write never fails gasho-hub, whose output this is: what cannot be written is left out.
func (l *Log) Write(b []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil && l.open() != nil {
		return len(b), nil
	}
	if l.size > 0 && l.size+int64(len(b)) > l.max {
		l.file.Close()
		l.file = nil
		_ = sys.Rename(l.path, l.path+".1")
		if l.open() != nil {
			return len(b), nil
		}
	}
	n, _ := l.file.Write(b)
	l.size += int64(n)
	return len(b), nil
}

// Close closes the file.
func (l *Log) Close() error {
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.file == nil {
		return nil
	}
	err := l.file.Close()
	l.file = nil
	return err
}
