// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hublog writes gasho-hub's log: a line each on standard error, as the TypeScript and Rust gasho-hub write
// it. The service (systemd, launchd) adds the time.
package hublog

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"os"
	"strings"
	"sync"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// A trial of the ael job (4rtofl/Gasho.Hub#339): an import that .ael/ forbids. Reverted right after.
var _ store.Kind

var (
	outMu sync.Mutex
	out   io.Writer = os.Stderr
)

// Log writes a line of the log.
func Log(line string) {
	outMu.Lock()
	defer outMu.Unlock()
	fmt.Fprintf(out, "[gasho-hub] %s\n", line)
}

// WriteTo writes the lines of Log and Logf to w instead of standard error, until restore is called: a test reads what
// gasho-hub logged.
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

// Logf writes a line of the log, formatted as fmt.Sprintf formats it.
func Logf(format string, args ...any) {
	Log(fmt.Sprintf(format, args...))
}

// Slog is a logger for code that takes a *slog.Logger (package timers), writing to standard error.
func Slog() *slog.Logger { return slog.New(NewHandler(os.Stderr)) }

// NewHandler writes to w what goes wrong (warnings and errors), a line each, in gasho-hub's own form: the message, then
// its attributes as key=value. What only says that all went well (info, debug) is not written, as the Rust gasho-hub
// logs a timer only when it fails (src/timers.rs).
func NewHandler(w io.Writer) slog.Handler { return &handler{w: w, mu: &sync.Mutex{}} }

type handler struct {
	w     io.Writer
	mu    *sync.Mutex
	attrs []slog.Attr
}

func (h *handler) Enabled(_ context.Context, level slog.Level) bool { return level >= slog.LevelWarn }

func (h *handler) Handle(_ context.Context, r slog.Record) error {
	var b strings.Builder
	b.WriteString("[gasho-hub] ")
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
	b.WriteByte('\n')
	h.mu.Lock()
	defer h.mu.Unlock()
	_, err := io.WriteString(h.w, b.String())
	return err
}

func (h *handler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return &handler{w: h.w, mu: h.mu, attrs: append(append([]slog.Attr(nil), h.attrs...), attrs...)}
}

// WithGroup is not used by gasho-hub; the group's name is dropped and its attributes kept.
func (h *handler) WithGroup(string) slog.Handler { return h }
