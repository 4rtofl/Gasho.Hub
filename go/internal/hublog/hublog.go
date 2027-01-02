// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hublog writes gasho-hub's log: a line each on standard error, in the form of the TypeScript and Rust
// gasho-hub, to which the service (systemd) adds the time; and, while gasho-hub serves (Begin), in files of its own with
// the time, the level and the source of each line (file.go; docs/logs.md). What is secret is hidden in both (redact.go).
//
// Registration codes, tokens, and what people and agents write (conversations, what plugins say) are not to be given to
// it: what hides secrets does not know them all. Local is for what may be on standard error only.
package hublog

import (
	"context"
	"fmt"
	"io"
	"log"
	"log/slog"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

var (
	outMu sync.Mutex
	out   io.Writer = os.Stderr
)

// to is the files the log is written to too, nil for none (Use). It is read without outMu, which a write to a standard
// error that nobody reads holds without end: a panic waits for nothing (Crash).
var to atomic.Pointer[files]

type files struct {
	*File
	// quiet: standard error is given the start and the failures alone.
	quiet bool
}

var noFile = NewRedactor()

// Log writes a line of the log.
func Log(line string) { tell(LevelInfo, source(), line, false) }

// Logf writes a line of the log, formatted as fmt.Sprintf formats it.
func Logf(format string, args ...any) {
	tell(LevelInfo, source(), fmt.Sprintf(format, args...), false)
}

// Warn writes a line that says that something went wrong, and gasho-hub goes on.
func Warn(line string) { tell(LevelWarn, source(), line, false) }

// Warnf is Warn, formatted as fmt.Sprintf formats it.
func Warnf(format string, args ...any) {
	tell(LevelWarn, source(), fmt.Sprintf(format, args...), false)
}

// Errorf writes a line that says that gasho-hub, or what was asked of it, failed.
func Errorf(format string, args ...any) {
	tell(LevelError, source(), fmt.Sprintf(format, args...), false)
}

// Start writes a line of the start, which standard error is always given.
func Start(line string) { tell(LevelInfo, source(), line, true) }

// stderrKept: standard error is kept in a file (KeepNoLocal, or a plain file without the log's files: Begin).
var stderrKept atomic.Bool

// KeepNoLocal has Local write nothing: what reads standard error keeps it in a file.
func KeepNoLocal() { stderrKept.Store(true) }

// Local writes a line on standard error alone, for what others wrote (what plugins say, which may be what a person
// wrote): it is kept in no file.
func Local(line string) {
	if stderrKept.Load() {
		return
	}
	_, redactor, quiet := target()
	if !quiet {
		toStderr(redactor.Redact(line))
	}
}

var (
	seldomMu    sync.Mutex
	seldomSaid  = map[string]*repeated{}
	seldomEvery = 10 * time.Minute
)

// repeated is when a line that repeats was last written, and how often it was not since.
type repeated struct {
	at   time.Time
	more int
}

// Seldomf is Warnf for what may repeat without end (a browser that is not registered and asks again and again): of the
// lines of a key, one in 10 minutes is written, with how many were not before it.
func Seldomf(key, format string, args ...any) {
	seldom(key, source(), fmt.Sprintf(format, args...))
}

func seldom(key, from, line string) {
	seldomMu.Lock()
	said := seldomSaid[key]
	if said != nil && time.Since(said.at) < seldomEvery {
		said.more++
		seldomMu.Unlock()
		return
	}
	if len(seldomSaid) >= 1000 {
		clear(seldomSaid)
	}
	seldomSaid[key] = &repeated{at: time.Now()}
	seldomMu.Unlock()
	if said != nil && said.more > 0 {
		line += fmt.Sprintf(" (%d more times before)", said.more)
	}
	tell(LevelWarn, from, line, false)
}

// Refused is Seldomf for what was asked from an address (http.Request.RemoteAddr) and refused, with why.
func Refused(remote, what, why string) {
	host := Host(remote)
	seldom(what+"\n"+why+"\n"+host, source(), fmt.Sprintf("refused %s from %s: %s", what, host, why))
}

// Host is the address of an http.Request.RemoteAddr, without its port.
func Host(remote string) string {
	if host, _, err := net.SplitHostPort(remote); err == nil {
		return host
	}
	return "an unknown address"
}

// tell writes a line to the files, and to standard error: of a plain file (launchd's, which nothing tidies), the start
// and what went wrong only, and what could not be written to the files.
func tell(level Level, from, line string, start bool) {
	file, redactor, quiet := target()
	line = redactor.Redact(line)
	written := file != nil && file.writeRedacted(level, from, line)
	if start || !quiet || !written || level <= LevelWarn {
		toStderr(line)
	}
}

func toStderr(line string) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Fprintf(out, "[gasho-hub] %s\n", line)
}

// Redact is a text without what is secret, as it is written to the log.
func Redact(text string) string {
	_, redactor, _ := target()
	return redactor.Redact(text)
}

func target() (*File, *Redactor, bool) {
	if f := to.Load(); f != nil {
		return f.File, f.opts.Redactor, f.quiet
	}
	return nil, noFile, false
}

func current() *File {
	file, _, _ := target()
	return file
}

// source is the package that called the function of this package that calls source.
func source() string {
	pcs := make([]uintptr, 1)
	// runtime.Callers, source, and who called it.
	if runtime.Callers(3, pcs) == 0 {
		return ""
	}
	return packageAt(pcs[0])
}

func packageAt(pc uintptr) string {
	frame, _ := runtime.CallersFrames([]uintptr{pc}).Next()
	name := frame.Function[strings.LastIndexByte(frame.Function, '/')+1:]
	name, _, _ = strings.Cut(name, ".")
	return name
}

// WriteTo writes the lines meant for standard error to w instead, until restore is called: a test reads what gasho-hub
// logged.
func WriteTo(w io.Writer) (restore func()) {
	outMu.Lock()
	defer outMu.Unlock()
	before := out
	out = w
	return func() {
		outMu.Lock()
		defer outMu.Unlock()
		out = before
	}
}

// Use has the log written to f too, until restore is called. failuresOnly: standard error is given the start and the
// failures alone.
func Use(f *File, failuresOnly bool) (restore func()) {
	// What a log said of what repeats, another has not.
	seldomMu.Lock()
	clear(seldomSaid)
	seldomMu.Unlock()
	before := to.Swap(&files{f, failuresOnly})
	return func() { to.Store(before) }
}

// Begin has the log written to files too (Dir), for as long as gasho-hub serves: until end is called. The commands,
// whose output is read by others (pair's), do not call it.
func Begin() (end func()) {
	st, err := os.Stderr.Stat()
	plain := err == nil && st.Mode().IsRegular()
	dir := Dir()
	if dir == "" {
		if !plain {
			return func() {}
		}
		// Every line goes to that file, but for Local's.
		before := stderrKept.Swap(true)
		return func() { stderrKept.Store(before) }
	}
	f := Open(Options{Dir: dir})
	// A panic before the first line has a file to go to (File.crash).
	if err := f.begin(); err != nil {
		toStderr(f.opts.Redactor.Redact(fmt.Sprintf("cannot write the run log: %v", err)))
	}
	restore := Use(f, plain)
	return func() {
		restore()
		f.Close()
	}
}

// Dir is the folder of the log's files: GASHO_HUB_RUNLOG, or that of the OS for logs; "" for none (GASHO_HUB_RUNLOG=off).
func Dir() string {
	switch dir := os.Getenv("GASHO_HUB_RUNLOG"); dir {
	case "":
		return defaultDir(runtime.GOOS, os.Getenv)
	case "off":
		return ""
	default:
		return dir
	}
}

func defaultDir(goos string, env func(string) string) string {
	home, rest := env("HOME"), []string{".local", "state", "gasho", "logs", "gasho-hub"}
	switch goos {
	case "darwin":
		rest = []string{"Library", "Logs", "gasho", "gasho-hub"}
	case "windows":
		// Beside gasho-hub's other files.
		home, rest = sys.DataDir(env), []string{"gasho", "logs", "gasho-hub"}
		if !filepath.IsAbs(home) {
			return ""
		}
	default:
		if state := env("XDG_STATE_HOME"); filepath.IsAbs(state) {
			home, rest = state, []string{"gasho", "logs", "gasho-hub"}
		}
	}
	if home == "" {
		return ""
	}
	return filepath.Join(append([]string{home}, rest...)...)
}

// ---- panics ----

// Go runs f in a goroutine, its panic logged (Crash). gasho-hub starts its goroutines with it.
func Go(f func()) {
	go func() {
		defer Crash()
		f()
	}()
}

// crashWait is how long a panic waits for its lines to be written: standard error may be one that nobody reads, and the
// disk may hang.
const crashWait = 2 * time.Second

// Crash, deferred, logs the panic that ends its goroutine, and ends gasho-hub as Go does for a panic, with 2, so that its
// service starts it again. Why, where and the stack are written to the files, then on standard error, without what is
// secret and without the arguments. It does not panic again: Go would write why on standard error as it is.
func Crash() {
	value := recover()
	if value == nil {
		return
	}
	place, stack := panicStack()
	written := make(chan struct{})
	go func() {
		defer close(written)
		// Of no use any more, and it may not be written what it was.
		defer func() { _ = recover() }()
		file, redactor, _ := target()
		text := redactor.Redact(fmt.Sprintf("%v (%s)", value, place)) + "\n" + stack
		if file != nil {
			file.crash(text)
		}
		toStderr("panic: " + text)
	}()
	select {
	case <-written:
	case <-time.After(crashWait):
	}
	os.Exit(2)
}

// PanicPlace is where the panic being recovered from was, for the function deferred that recovers: the function, the file
// and the line.
func PanicPlace() string {
	place, _ := panicStack()
	return place
}

// panicStack is PanicPlace, and the calls that led there, a line each, without their arguments.
func panicStack() (place, stack string) {
	pcs := make([]uintptr, 64)
	frames := runtime.CallersFrames(pcs[:runtime.Callers(2, pcs)])
	var calls []string
	panicked := false
	for more := true; more; {
		var frame runtime.Frame
		frame, more = frames.Next()
		if frame.Function == "runtime.gopanic" {
			// One that a function deferred went on with is of the first.
			panicked, calls = true, nil
		} else if panicked && !strings.HasPrefix(frame.Function, "runtime.") && !strings.HasPrefix(frame.Function, "internal/runtime/") {
			calls = append(calls, fmt.Sprintf("%s at %s:%d", frame.Function[strings.LastIndexByte(frame.Function, '/')+1:], filepath.Base(frame.File), frame.Line))
		}
	}
	if len(calls) == 0 {
		return "at a place not known", ""
	}
	return calls[0], strings.Join(calls, "\n")
}

// ---- the logs of others ----

// HTTPErrors is a logger for http.Server.ErrorLog: what it says is a warning, and a request's panic, which net/http
// takes, an error.
func HTTPErrors() *log.Logger { return log.New(httpErrors{}, "", 0) }

type httpErrors struct{}

func (httpErrors) Write(p []byte) (int, error) {
	line := strings.TrimRight(string(p), "\n")
	if strings.HasPrefix(line, "http: panic serving") {
		tell(LevelError, "panic", line, false)
	} else {
		tell(LevelWarn, "http", line, false)
	}
	return len(p), nil
}

// Slog is a logger for code that takes a *slog.Logger (package timers, Laravel Go), writing to the log.
func Slog() *slog.Logger {
	return slog.New(&handler{write: func(r slog.Record, line string) error {
		level := LevelWarn
		if r.Level >= slog.LevelError {
			level = LevelError
		}
		tell(level, packageAt(r.PC), line, false)
		return nil
	}})
}

// NewHandler writes to w what goes wrong (warnings and errors), a line each, in gasho-hub's own form: the message, then
// its attributes as key=value. What only says that all went well (info, debug) is not written, as the Rust gasho-hub
// logs a timer only when it fails (src/timers.rs).
func NewHandler(w io.Writer) slog.Handler {
	var mu sync.Mutex
	return &handler{write: func(_ slog.Record, line string) error {
		mu.Lock()
		defer mu.Unlock()
		_, err := fmt.Fprintf(w, "[gasho-hub] %s\n", line)
		return err
	}}
}

type handler struct {
	write func(r slog.Record, line string) error
	attrs []slog.Attr
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelWarn }

func (h *handler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString(r.Message)
	write := func(a slog.Attr) bool {
		if a.Equal(slog.Attr{}) {
			return true
		}
		fmt.Fprintf(&b, " %s=%v", a.Key, a.Value.Resolve())
		return true
	}
	for _, a := range h.attrs {
		write(a)
	}
	r.Attrs(write)
	return h.write(r, b.String())
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{write: h.write, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

// WithGroup is not used by gasho-hub; the group's name is dropped and its attributes kept.
func (h *handler) WithGroup(string) slog.Handler { return h }
