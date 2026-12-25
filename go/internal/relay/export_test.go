// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "time"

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

// CommandsTimeUp is the time of every command waiting for its working server's answer up, as their timers would take
// it (commandTimeout), once the relay has taken all that was given it before.
func (h *Hub) CommandsTimeUp() {
	h.enqueue(func() error {
		for rid := range h.commands {
			h.commandTimeUp(rid)
		}
		return nil
	})
}
