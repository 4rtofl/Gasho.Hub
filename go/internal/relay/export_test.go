// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"sync"
	"time"
)

// The lists of sessions waiting to be written to hub.db wait for the tests to say the time is up
// (SessionsWriteTimeUp), not for the clock: the timers are not reached within a test.
func init() {
	sessionsWriteAfter = time.Hour
}

// SessionsWriteTimeUp is the time of every list of sessions waiting to be written up, as their timers would take it
// (sessionsWriteWait after the first change), once the relay has taken all that was given it before. It returns once
// it is taken.
func (h *Hub) SessionsWriteTimeUp() {
	taken := make(chan struct{})
	h.enqueue(func() error {
		defer close(taken)
		for id, u := range h.unsaved {
			h.saveUnsaved(id, u)
		}
		return nil
	})
	select {
	case <-taken:
	case <-h.done:
	}
}

// within runs f in the event loop, once the relay has taken all that was given it before, and returns once it is run.
func (h *Hub) within(f func()) {
	taken := make(chan struct{})
	h.enqueue(func() error {
		defer close(taken)
		f()
		return nil
	})
	select {
	case <-taken:
	case <-h.done:
	}
}

// ViewsLeft is how many views are kept of pages that are away.
func (h *Hub) ViewsLeft() (n int) {
	h.within(func() {
		for _, v := range h.plugins.views {
			if v.client == nil {
				n++
			}
		}
	})
	return n
}

// Pages is how many pages are connected.
func (h *Hub) Pages() (n int) {
	h.within(func() { n = len(h.clients) })
	return n
}

// TimePassesForViews has the views kept of pages that are away looked at as they are to be once d passed from now.
func (h *Hub) TimePassesForViews(d time.Duration) {
	h.within(func() {
		h.hideViewsLeft(time.Now().Add(d))
		h.closeViewsLeft(time.Now().Add(d))
	})
}

// CommandsTimeUp is the time of every command waiting for its working server's answer up, as their timers would take
// it (commandTimeout).
func (h *Hub) CommandsTimeUp() {
	h.within(func() {
		for rid := range h.commands {
			h.commandTimeUp(rid)
		}
	})
}

// LogsTimeUp is the time of every request for a log up, as their timers would take it (requestTimeout).
func (h *Hub) LogsTimeUp() {
	h.within(func() {
		for _, id := range h.logsOf(func(*logRequest) bool { return true }) {
			h.logTimeUp(id)
		}
	})
}

// Stall has the event loop take nothing until release is called: what the connections send meanwhile waits, and waiting
// returns once n are.
func (h *Hub) Stall() (waiting func(n int) bool, release func()) {
	stalled, released := make(chan struct{}), make(chan struct{})
	h.enqueue(func() error {
		close(stalled)
		<-released
		return nil
	})
	<-stalled
	waiting = func(n int) bool {
		for end := time.Now().Add(5 * time.Second); time.Now().Before(end); time.Sleep(time.Millisecond) {
			h.mu.Lock()
			have := len(h.events)
			h.mu.Unlock()
			if have >= n {
				return true
			}
		}
		return false
	}
	return waiting, sync.OnceFunc(func() { close(released) })
}
