// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package timers

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type logged struct {
	mu  sync.Mutex
	buf bytes.Buffer
}

func (l *logged) Write(p []byte) (int, error) {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.Write(p)
}

func (l *logged) String() string {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.buf.String()
}

func logger() (*slog.Logger, *logged) {
	l := &logged{}
	return slog.New(slog.NewTextHandler(l, nil)), l
}

func TestTheFirstRunIsOneIntervalAfterTheStartAndRunsDoNotOverlap(t *testing.T) {
	log, _ := logger()
	var runs, running, overlapped atomic.Int32
	started := time.Now()
	var first atomic.Int64
	r := Start(context.Background(), log, crash, Timer{Name: "t", Every: 50 * time.Millisecond, Run: func(context.Context) error {
		if running.Add(1) > 1 {
			overlapped.Store(1)
		}
		defer running.Add(-1)
		if runs.Add(1) == 1 {
			first.Store(int64(time.Since(started)))
		}
		time.Sleep(120 * time.Millisecond)
		return nil
	}})
	time.Sleep(400 * time.Millisecond)
	if err := r.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Duration(first.Load()); d < 50*time.Millisecond {
		t.Errorf("the first run came %v after the start", d)
	}
	if n := runs.Load(); n < 2 || n > 4 {
		t.Errorf("%d runs in 400 ms of runs of 120 ms every 50 ms", n)
	}
	if overlapped.Load() != 0 {
		t.Error("runs overlapped")
	}
}

// crash is what a goroutine defers, in the place of hublog.Crash: a panic is the test's.
func crash() {}

// A panic that is not of a run is given to crash, which ends gasho-hub.
func TestAPanicOfTheTimerItselfIsGivenToCrash(t *testing.T) {
	log, _ := logger()
	got := make(chan any, 1)
	// A ticker cannot be made for it.
	Start(context.Background(), log, func() { got <- recover() }, Timer{Name: "p"})
	select {
	case v := <-got:
		if v == nil {
			t.Error("no panic")
		}
	case <-time.After(10 * time.Second):
		t.Fatal("not given")
	}
}

func TestAPanicIsLoggedAsAFailureAndTheTimerGoesOn(t *testing.T) {
	log, out := logger()
	var runs atomic.Int32
	r := Start(context.Background(), log, crash, Timer{Name: "p", Every: 20 * time.Millisecond, Run: func(context.Context) error {
		if runs.Add(1) == 1 {
			panic("boom")
		}
		return nil
	}})
	time.Sleep(150 * time.Millisecond)
	_ = r.Stop(context.Background())
	if runs.Load() < 2 {
		t.Errorf("%d runs", runs.Load())
	}
	if !strings.Contains(out.String(), "timer failed") || !strings.Contains(out.String(), "panic: boom") {
		t.Errorf("log: %s", out)
	}
}

func TestStopWaitsForTheRunInProgressAndStartsNoMore(t *testing.T) {
	log, _ := logger()
	var runs, done atomic.Int32
	inRun := make(chan struct{}, 1)
	r := Start(context.Background(), log, crash, Timer{Name: "w", Every: 20 * time.Millisecond, Run: func(context.Context) error {
		runs.Add(1)
		select {
		case inRun <- struct{}{}:
		default:
		}
		time.Sleep(100 * time.Millisecond)
		done.Add(1)
		return nil
	}})
	<-inRun
	if err := r.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if runs.Load() != done.Load() {
		t.Fatalf("Stop returned while a run was in progress (%d started, %d done)", runs.Load(), done.Load())
	}
	n := runs.Load()
	time.Sleep(80 * time.Millisecond)
	if runs.Load() != n {
		t.Fatal("a run started after Stop")
	}
}

func TestStopCutsARunThatOutlastsItsTimeWithErrShutdown(t *testing.T) {
	log, out := logger()
	inRun := make(chan struct{})
	var cause atomic.Value
	r := Start(context.Background(), log, crash, Timer{Name: "slow", Every: 10 * time.Millisecond, Run: func(ctx context.Context) error {
		close(inRun)
		<-ctx.Done()
		cause.Store(context.Cause(ctx))
		return ctx.Err()
	}})
	<-inRun
	deadline, cancel := context.WithTimeout(context.Background(), 50*time.Millisecond)
	defer cancel()
	started := time.Now()
	if err := r.Stop(deadline); !errors.Is(err, ErrShutdown) {
		t.Fatalf("Stop: %v", err)
	}
	if d := time.Since(started); d > time.Second {
		t.Fatalf("Stop took %v", d)
	}
	if c, _ := cause.Load().(error); !errors.Is(c, ErrShutdown) {
		t.Fatalf("the run's context ended with %v", c)
	}
	if !strings.Contains(out.String(), "timer cut short") {
		t.Errorf("log: %s", out)
	}
}

func TestWithNothingRunningStopIsAtOnce(t *testing.T) {
	log, _ := logger()
	r := Start(context.Background(), log, crash, Timer{Name: "idle", Every: time.Hour, Run: func(context.Context) error { return nil }})
	started := time.Now()
	if err := r.Stop(context.Background()); err != nil {
		t.Fatal(err)
	}
	if d := time.Since(started); d > 100*time.Millisecond {
		t.Fatalf("Stop took %v", d)
	}
}
