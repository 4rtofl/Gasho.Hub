// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

func (h *hubT) idle() relay.Idle {
	h.t.Helper()
	got, err := h.hub.Idle(context.Background())
	if err != nil {
		h.t.Fatal(err)
	}
	return got
}

// The staging stage is told when a person last did something on a screen, and how many sessions an agent is taking a
// turn in (4rtofl/Gasho.Epic#614). A page left open, with what it sends by itself, does not count as a person.
func TestTheStagingStageIsToldWhenAPersonLastDidSomethingAndHowManySessionsAreAtWork(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.10.0")
	if got := h.idle(); got != (relay.Idle{}) {
		t.Fatalf("at the start: %+v", got)
	}

	// What a page sends by itself: not a person.
	for _, m := range []map[string]any{
		{"type": "presence", "visible": true},
		{"type": "features", "features": []any{"machine.sessions"}},
		{"type": "transcript.watch", "machine": machine, "sessionIds": []any{"s1"}},
		{"type": "machine.get", "machine": machine},
		{"type": "token.days.get"},
		{"type": "notification.read", "ids": []any{}},
		{"type": "plugin.catalog.get"},
		{"type": "session.history", "requestId": "h", "machine": machine},
		{"type": "github.refs.resolve", "requestId": "r", "machine": machine, "sessionId": "s1", "messageKey": "m1", "text": "#123", "numbers": []any{float64(123)}},
	} {
		browser.send(m)
	}
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
	if got := h.idle(); got.LastUserInputAt != 0 {
		t.Fatalf("a page left open counted as a person: %+v", got)
	}

	// Busy sessions count; one waiting for an answer, or idle, does not.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "busy", "managed": true},
		map[string]any{"sessionId": "s2", "cwd": "/x", "status": "waiting", "managed": true},
		map[string]any{"sessionId": "s3", "cwd": "/x", "status": "idle", "managed": true},
		map[string]any{"sessionId": "s4", "cwd": "/x", "status": "busy", "managed": true},
	}})
	browser.next("machine", "machine.sessions")
	if got := h.idle(); got.BusySessions != 2 || got.LastUserInputAt != 0 {
		t.Fatalf("sessions at work: %+v", got)
	}

	// A message sent to a session is a person's.
	before := time.Now().UnixMilli()
	browser.send(map[string]any{"type": "session.input", "requestId": "c", "machine": machine, "sessionId": "s3", "text": "直して"})
	daemon.next("session.input")
	got := h.idle()
	if got.LastUserInputAt < before || got.LastUserInputAt > time.Now().UnixMilli() {
		t.Fatalf("after a message: %+v (from %d)", got, before)
	}
	// And stays as it was while the page goes on by itself.
	browser.send(map[string]any{"type": "presence", "visible": true})
	browser.send(map[string]any{"type": "ping"})
	browser.next("pong")
	if again := h.idle(); again.LastUserInputAt != got.LastUserInputAt {
		t.Fatalf("moved by the page: %+v, was %+v", again, got)
	}

	// The sessions of a working server gone are not at work here.
	daemon.c.Close(websocket.StatusNormalClosure, "")
	browser.next("machine")
	if got := h.idle(); got.BusySessions != 0 {
		t.Fatalf("offline: %+v", got)
	}
}
