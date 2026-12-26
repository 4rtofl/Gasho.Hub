// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package webport

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/port"
)

const (
	// Every is how often gasho-hub looks whether gasho-web's port is free.
	Every = 10 * time.Second
	// FreeFor is how long the port is to have been free, on a machine with gasho-web: it is started again within a
	// moment as it is updated, or later than gasho-hub as the machine starts, and its port is not taken from it then.
	FreeFor = 30 * time.Second
	// stopTimeout is how long the requests in progress may take once gasho-hub stops.
	stopTimeout = 2 * time.Second
)

// Taker takes gasho-web's port once it is free, without gasho-hub being started again, and serves Handler there until
// gasho-hub stops. A port in use is never a failure of gasho-hub.
type Taker struct {
	Host string
	Port int
	// Wait is how long the port is to have been free: FreeFor on a machine with gasho-web, else 0 (taken at once).
	Wait    time.Duration
	Every   time.Duration
	Handler http.Handler
	Log     func(string)
}

// Run looks for the port until it has it, then serves there; it returns once ctx has ended and the port is given back.
func (t Taker) Run(ctx context.Context) {
	said := ""
	say := func(what string) {
		if what != said {
			t.Log(what)
			said = what
		}
	}
	var free time.Time // since when the port is free: zero while it is in use
	for {
		if port.Answered(t.Host, t.Port) {
			free = time.Time{}
			say(t.waiting())
		} else {
			if free.IsZero() {
				free = time.Now()
			}
			if time.Since(free) >= t.Wait {
				listener, err := port.Listen(t.Host, t.Port)
				if err == nil {
					t.serve(ctx, listener)
					return
				}
				free = time.Time{}
				if errors.Is(err, port.ErrInUse) {
					say(t.waiting())
				} else {
					say(fmt.Sprintf("cannot listen on port %d: %v", t.Port, err))
				}
			}
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(t.Every):
		}
	}
}

func (t Taker) waiting() string {
	return fmt.Sprintf("port %d (gasho-web's) is in use; %s is answered there once it is free", t.Port, WellKnownPath)
}

func (t Taker) serve(ctx context.Context, listener net.Listener) {
	t.Log(fmt.Sprintf("took port %d (gasho-web's): it answers %s and shows how to get the app", t.Port, WellKnownPath))
	server := &http.Server{Handler: t.Handler, ReadHeaderTimeout: 10 * time.Second, IdleTimeout: time.Minute}
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		t.Log(fmt.Sprintf("stopped answering on port %d: %v", t.Port, err))
		return
	case <-ctx.Done():
	}
	deadline, cancel := context.WithTimeout(context.Background(), stopTimeout)
	defer cancel()
	if server.Shutdown(deadline) != nil {
		_ = server.Close()
	}
}
