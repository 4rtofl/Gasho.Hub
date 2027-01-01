// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package pluginhost runs gasho-plugin-host, the program that runs the hub parts of plugins (plugin API 2, hub.wasm),
// as a child process of gasho-hub (4rtofl/Gasho.Epic#1176, 4rtofl/Gasho.Hub#335; docs/wasm-plugins.md). The two say
// HubToPluginHost and PluginHostToHub of Gasho.Daemon's protocol to each other as gasho-daemon and `node daemon.js` do:
// one message per line of JSON over a Unix socket the child has at fd 3. It stops its parts and ends when the socket
// closes. What it writes to stderr (and stdout) goes to gasho-hub's log, a line each.
package pluginhost

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"sync"
	"syscall"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

const (
	// MaxLine is a line gasho-plugin-host may send, at most: a view's tree is at most 4 MiB of JSON, with room.
	MaxLine = 8 << 20
	// Stop is how long it may take to end once its socket is closed (its parts' lifecycle.stop take up to 5 s), before
	// it is killed.
	Stop = 10 * time.Second
)

// Config is how gasho-plugin-host is started.
type Config struct {
	// Path is its program.
	Path string
	// Args are its arguments (--cache-dir <folder>).
	Args []string
	// Env is its environment: gasho-hub's when nil.
	Env []string
}

// Process is one gasho-plugin-host that runs.
type Process struct {
	cmd  *exec.Cmd
	conn net.Conn
	mu   sync.Mutex
	// queue is what is still to write, in order; closed once Close was called.
	queue  [][]byte
	closed bool
	wake   chan struct{}
	ended  chan struct{}
}

// Start starts gasho-plugin-host. Each line it sends goes to onLine (in a goroutine of its own, one at a time, in their
// order); once it has ended and its lines are all read, onEnd is told why (nil: it exited 0). Neither is called after
// Start fails.
func Start(c Config, onLine func([]byte), onEnd func(error)) (*Process, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return nil, fmt.Errorf("socketpair: %w", err)
	}
	ours := os.NewFile(uintptr(fds[0]), "gasho-plugin-host socket")
	theirs := os.NewFile(uintptr(fds[1]), "gasho-plugin-host socket (child)")
	conn, err := net.FileConn(ours)
	ours.Close()
	if err != nil {
		theirs.Close()
		return nil, err
	}
	cmd := exec.Command(c.Path, c.Args...)
	cmd.Env = c.Env
	// fd 3.
	cmd.ExtraFiles = []*os.File{theirs}
	cmd.Stdin = nil
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		theirs.Close()
		conn.Close()
		return nil, err
	}
	stderr, err := cmd.StderrPipe()
	if err != nil {
		theirs.Close()
		conn.Close()
		return nil, err
	}
	// Its own process group: a signal to gasho-hub's group (^C in a terminal) is not one to it; it ends as its socket
	// closes.
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		theirs.Close()
		conn.Close()
		return nil, fmt.Errorf("%s: %w", c.Path, err)
	}
	// The child has its own; ours would keep the socket open after it ended.
	theirs.Close()
	p := &Process{cmd: cmd, conn: conn, wake: make(chan struct{}, 1), ended: make(chan struct{})}
	var logs sync.WaitGroup
	logs.Add(2)
	hublog.Go(func() {
		defer logs.Done()
		logLines(stdout)
	})
	hublog.Go(func() {
		defer logs.Done()
		logLines(stderr)
	})
	hublog.Go(p.write)
	read := make(chan error, 1)
	hublog.Go(func() { read <- p.read(onLine) })
	hublog.Go(func() {
		readErr := <-read
		// What it says on its way out is in the log before its end is told.
		logs.Wait()
		waitErr := cmd.Wait()
		p.mu.Lock()
		p.closed = true
		p.mu.Unlock()
		p.signal()
		conn.Close()
		close(p.ended)
		if waitErr == nil && readErr != nil {
			waitErr = readErr
		}
		onEnd(waitErr)
	})
	return p, nil
}

// Send writes a line (msg, without its "\n") to gasho-plugin-host, after those sent before. Nothing once it is closed.
func (p *Process) Send(msg []byte) {
	line := make([]byte, 0, len(msg)+1)
	line = append(append(line, msg...), '\n')
	p.mu.Lock()
	if !p.closed {
		p.queue = append(p.queue, line)
	}
	p.mu.Unlock()
	p.signal()
}

func (p *Process) signal() {
	select {
	case p.wake <- struct{}{}:
	default:
	}
}

// write writes what is sent, in order, until it is closed (and what was sent before Close is written).
func (p *Process) write() {
	for {
		p.mu.Lock()
		queue, closed := p.queue, p.closed
		p.queue = nil
		p.mu.Unlock()
		for _, line := range queue {
			if _, err := p.conn.Write(line); err != nil {
				return
			}
		}
		if closed {
			// Its end of the socket closes: it stops its parts and ends.
			if uc, ok := p.conn.(*net.UnixConn); ok {
				_ = uc.CloseWrite()
			} else {
				_ = p.conn.Close()
			}
			return
		}
		<-p.wake
	}
}

// read passes each line it sends to onLine, until its end of the socket closes.
func (p *Process) read(onLine func([]byte)) error {
	r := bufio.NewReaderSize(p.conn, 64*1024)
	var long []byte
	for {
		chunk, err := r.ReadSlice('\n')
		switch {
		case err == nil:
			line := chunk[:len(chunk)-1]
			if long != nil {
				line = append(long, line...)
				long = nil
			}
			if len(line) > 0 {
				onLine(bytes.Clone(line))
			}
		case errors.Is(err, bufio.ErrBufferFull):
			long = append(long, chunk...)
			if len(long) > MaxLine {
				// One that says more than it may is stopped.
				p.Kill()
				return fmt.Errorf("gasho-plugin-host sent a line of more than %d MiB", MaxLine>>20)
			}
		default:
			return nil
		}
	}
}

// Close closes the socket once what was sent is written: gasho-plugin-host stops its parts and ends. It is killed
// when it has not ended within Stop.
func (p *Process) Close() {
	p.mu.Lock()
	p.closed = true
	p.mu.Unlock()
	p.signal()
	hublog.Go(func() {
		select {
		case <-p.ended:
		case <-time.After(Stop):
			p.Kill()
		}
	})
}

// Kill ends it at once (SIGKILL to its process group).
func (p *Process) Kill() {
	if p.cmd.Process != nil {
		_ = syscall.Kill(-p.cmd.Process.Pid, syscall.SIGKILL)
	}
}

// Ended is closed once it has ended and its end was told.
func (p *Process) Ended() <-chan struct{} { return p.ended }

// Pid is its process id.
func (p *Process) Pid() int { return p.cmd.Process.Pid }

// logLines writes what it says on gasho-hub's standard error, a line each (the first 4 KiB of a longer one). It is not
// kept in the log's files: plugins say what they like in it, what people and agents wrote too.
func logLines(r io.Reader) {
	br := bufio.NewReaderSize(r, 4096)
	for {
		line, err := br.ReadSlice('\n')
		if len(line) > 0 {
			hublog.Local("gasho-plugin-host: " + string(bytes.TrimRight(line, "\r\n")))
		}
		for errors.Is(err, bufio.ErrBufferFull) {
			_, err = br.ReadSlice('\n')
		}
		if err != nil {
			return
		}
	}
}
