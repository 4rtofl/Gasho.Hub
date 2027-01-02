// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package timers runs gasho-hub's timers outside Laravel Go: Laravel Go's own Ticks start only inside App.Serve
// (startTicks is not exported, ticks.go:170), and gasho-hub serves the application behind its own http.Server. This
// package does not depend on Laravel Go.
//
// Each timer runs as the TypeScript gasho-hub's setInterval does: first one interval after the start, then every
// interval. A timer's runs never overlap: while one runs, the ticks it misses are dropped (time.Ticker).
package timers

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"
)

// ErrShutdown is the cause of a run's context when the server stopped before the run finished.
var ErrShutdown = errors.New("timers: the server stopped before the run finished")

// Timer is one repeating piece of work.
type Timer struct {
	Name  string
	Every time.Duration
	// Run does the work. Its context ends (with ErrShutdown as its cause) when the shutdown's time is up.
	Run func(ctx context.Context) error
}

// Running is the timers once started.
type Running struct {
	stop    chan struct{}
	cut     context.CancelCauseFunc
	running sync.WaitGroup
	crash   func()
}

// Start runs each timer until Stop. ctx is the context of every run (the application's, for the database). crash is
// deferred by the goroutines, for a panic that is not of a run (hublog.Crash, which this package does not know of).
func Start(ctx context.Context, logger *slog.Logger, crash func(), timers ...Timer) *Running {
	runs, cut := context.WithCancelCause(ctx)
	r := &Running{stop: make(chan struct{}), cut: cut, crash: crash}
	for _, t := range timers {
		r.running.Go(func() {
			defer crash()
			ticker := time.NewTicker(t.Every)
			defer ticker.Stop()
			for {
				select {
				case <-r.stop:
					return
				case <-ticker.C:
				}
				// A tick and Stop at once: Stop wins.
				select {
				case <-r.stop:
					return
				default:
				}
				once(runs, logger, t)
			}
		})
	}
	return r
}

// once runs a timer one time, and logs how it ended. A panic is logged as a failure, and the timer goes on.
func once(ctx context.Context, logger *slog.Logger, t Timer) {
	started := time.Now()
	logger.Info("timer started", "timer", t.Name)
	err := func() (err error) {
		defer func() {
			if p := recover(); p != nil {
				err = fmt.Errorf("panic: %v", p)
			}
		}()
		return t.Run(ctx)
	}()
	switch {
	case err == nil:
		logger.Info("timer ran", "timer", t.Name, "took", time.Since(started))
	case errors.Is(context.Cause(ctx), ErrShutdown):
		logger.Warn("timer cut short", "timer", t.Name, "error", err)
	default:
		logger.Error("timer failed", "timer", t.Name, "error", err)
	}
}

// Stop starts no more runs and waits for the runs in progress until ctx ends. Then it ends their context with
// ErrShutdown, waits for them to return, and says so.
func (r *Running) Stop(ctx context.Context) error {
	close(r.stop)
	done := make(chan struct{})
	go func() {
		defer r.crash()
		r.running.Wait()
		close(done)
	}()
	select {
	case <-done:
		r.cut(nil)
		return nil
	case <-ctx.Done():
	}
	r.cut(ErrShutdown)
	<-done
	return ErrShutdown
}
