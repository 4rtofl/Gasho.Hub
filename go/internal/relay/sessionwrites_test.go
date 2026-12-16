// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// What of a working server's list of sessions is written to hub.db, and when (docs/sessions.md "hub.db",
// 4rtofl/Gasho.Epic#919): the sessions, their order, a status or a work at once; any other change once, with those
// that follow it, 5 seconds after it.

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/coder/websocket"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// watchWrites records each write of the machines of hub.db from now on; the function it gives is the lists written
// for a working server, in the order they were.
func (h *hubT) watchWrites() func(machine string) []any {
	h.t.Helper()
	for _, q := range []string{
		"CREATE TABLE machine_writes (machine TEXT NOT NULL, sessions TEXT NOT NULL)",
		"CREATE TRIGGER machine_inserted AFTER INSERT ON machines BEGIN INSERT INTO machine_writes VALUES (NEW.id, NEW.sessions); END",
		"CREATE TRIGGER machine_updated AFTER UPDATE ON machines BEGIN INSERT INTO machine_writes VALUES (NEW.id, NEW.sessions); END",
	} {
		if _, err := db.Unprepared(h.ctx, q); err != nil {
			h.t.Fatal(err)
		}
	}
	return func(machine string) []any {
		h.t.Helper()
		rows, err := db.Select[string](h.ctx, "SELECT sessions FROM machine_writes WHERE machine = ? ORDER BY rowid", machine)
		if err != nil {
			h.t.Fatal(err)
		}
		out := make([]any, 0, len(rows))
		for _, text := range rows {
			var v any
			if err := json.Unmarshal([]byte(text), &v); err != nil {
				h.t.Fatal(err)
			}
			out = append(out, v)
		}
		return out
	}
}

// another registers another working server and connects its gasho-daemon.
func (h *hubT) another(name string) (machine string, daemon *peer) {
	h.t.Helper()
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": name}, nil)
	daemon, err := h.dial("/ws/daemon", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.92.0"})
	daemon.next("welcome")
	return m["deviceId"].(string), daemon
}

// taken returns once the relay has taken all that the gasho-daemon sent before: the answer to a message of its own (a
// worktree.name refused, which tells nothing to the browsers).
func taken(t *testing.T, daemon *peer) {
	t.Helper()
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "taken", "path": 1, "name": "a"})
	for m := daemon.next(""); m["type"] != "worktree.name.result"; m = daemon.next("") {
	}
}

// contextOf is the context of each session of a list (as written to hub.db), by its id.
func contextOf(list any) map[string]any {
	out := map[string]any{}
	l, _ := list.([]any)
	for _, s := range l {
		s, _ := s.(map[string]any)
		id, _ := s["sessionId"].(string)
		out[id] = s["context"]
	}
	return out
}

func writtenSession(id, status string, context int) map[string]any {
	return map[string]any{"sessionId": id, "cwd": "/x/" + id, "status": status, "context": map[string]any{"percent": context}}
}

// A change of a session's details alone (its context), however many come, is not written at once: the list as it is
// once the time is up (5 seconds after the first) is written once, as told whole or as the sessions that changed. One
// written at once meanwhile (a status) leaves nothing to write then. A working server removed meanwhile is not made
// again in hub.db. The time is up when the test says it is (relay's export_test.go), not by the clock.
func TestChangesOfTheDetailsOfSessionsAreWrittenOnceTogether(t *testing.T) {
	s := startSessions(t)
	h := s.h
	cleared, clearedDaemon := h.another("cleared")
	removed, removedDaemon := h.another("removed")
	// From here: the hellos wrote each machine.
	writes := h.watchWrites()

	s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "idle", 0), writtenSession("s2", "idle", 0)}})
	clearedDaemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("c1", "idle", 0)}})
	removedDaemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("r1", "idle", 0)}})
	for _, d := range []*peer{s.daemon, clearedDaemon, removedDaemon} {
		taken(t, d)
	}
	for _, m := range []string{s.machine, cleared, removed} {
		if n := len(writes(m)); n != 1 {
			t.Fatalf("%s: the sessions that came were written %d time(s)", m, n)
		}
	}

	// The context alone, 60 times: half as the whole list, half as the sessions that changed.
	clearedDaemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("c1", "idle", 1)}})
	removedDaemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("r1", "idle", 1)}})
	for i := 1; i <= 60; i++ {
		if i%2 == 0 {
			s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{writtenSession("s1", "idle", i)}})
		} else {
			s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "idle", i), writtenSession("s2", "idle", 0)}})
		}
	}
	for _, d := range []*peer{s.daemon, clearedDaemon, removedDaemon} {
		taken(t, d)
	}
	for _, m := range []string{s.machine, cleared, removed} {
		if n := len(writes(m)); n != 1 {
			t.Fatalf("%s: the context alone was written: %d write(s)", m, n)
		}
	}
	// A status is written at once, with the context before it.
	clearedDaemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("c1", "busy", 2)}})
	taken(t, clearedDaemon)
	if w := writes(cleared); len(w) != 2 || contextOf(w[1])["c1"].(map[string]any)["percent"] != float64(2) {
		t.Fatalf("the status: %v", w)
	}
	// Its registration revoked: its row is deleted, and the relay forgets it.
	if ok, err := store.RevokeDevice(h.ctx, removed, time.Now().UnixMilli()); err != nil || !ok {
		t.Fatalf("revoke: %v %v", ok, err)
	}
	h.hub.DeviceRevoked(removed)
	removedDaemon.closed()

	// Once, as the list is when the time is up; not again.
	h.hub.SessionsWriteTimeUp()
	h.hub.SessionsWriteTimeUp()
	w := writes(s.machine)
	if len(w) != 2 {
		t.Fatalf("written %d time(s): %v", len(w), w)
	}
	if c := contextOf(w[1]); c["s1"].(map[string]any)["percent"] != float64(60) || c["s2"] == nil {
		t.Fatalf("written: %v", w[1])
	}
	if c := contextOf(s.kept()); c["s1"].(map[string]any)["percent"] != float64(60) {
		t.Fatalf("kept: %v", c)
	}
	// Nothing left to write of the one written at once; the one removed is not made again.
	if n := len(writes(cleared)); n != 2 {
		t.Fatalf("cleared: written %d time(s)", n)
	}
	if n, err := db.SelectOne[int64](h.ctx, "SELECT count(*) FROM machines WHERE id = ?", removed); err != nil || n != 0 {
		t.Fatalf("removed: %d row(s) %v", n, err)
	}

	// What changes after that waits again, and is written once its time is up.
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{writtenSession("s1", "idle", 61)}})
	taken(t, s.daemon)
	if n := len(writes(s.machine)); n != 2 {
		t.Fatalf("written at once: %d write(s)", n)
	}
	h.hub.SessionsWriteTimeUp()
	if w := writes(s.machine); len(w) != 3 || contextOf(w[2])["s1"].(map[string]any)["percent"] != float64(61) {
		t.Fatalf("written: %v", w)
	}
}

// The sessions, their order and a status (with it a work) are written at once, as told whole or as the sessions that
// changed; the tokens alone are not.
func TestTheSessionsTheirOrderAndAStatusAreWrittenAtOnce(t *testing.T) {
	s := startSessions(t)
	writes := s.h.watchWrites()
	ids := func(list any) []string {
		var out []string
		l, _ := list.([]any)
		for _, x := range l {
			out = append(out, x.(map[string]any)["sessionId"].(string))
		}
		return out
	}
	withTokens := writtenSession("s1", "waiting", 0)
	withTokens["tokens"] = map[string]any{"input": 5}
	steps := []struct {
		what string
		msg  map[string]any
		ids  []string
		// written is whether it is written at once.
		written bool
	}{
		{"added", map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "idle", 0)}}, []string{"s1"}, true},
		{"added, as what changed", map[string]any{"type": "sessions.changed", "ids": []any{"s1", "s2"}, "sessions": []any{writtenSession("s2", "idle", 0)}}, []string{"s1", "s2"}, true},
		{"into work", map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "busy", 0), writtenSession("s2", "idle", 0)}}, []string{"s1", "s2"}, true},
		{"waiting, as what changed", map[string]any{"type": "sessions.changed", "sessions": []any{writtenSession("s1", "waiting", 0)}}, []string{"s1", "s2"}, true},
		{"the tokens alone", map[string]any{"type": "sessions.changed", "sessions": []any{withTokens}}, []string{"s1", "s2"}, false},
		{"another order", map[string]any{"type": "sessions", "sessions": []any{writtenSession("s2", "idle", 0), writtenSession("s1", "waiting", 0)}}, []string{"s2", "s1"}, true},
		{"another order, as what changed", map[string]any{"type": "sessions.changed", "ids": []any{"s1", "s2"}, "sessions": []any{}}, []string{"s1", "s2"}, true},
		{"gone", map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "waiting", 0)}}, []string{"s1"}, true},
		{"out of work, as what changed", map[string]any{"type": "sessions.changed", "sessions": []any{writtenSession("s1", "idle", 0)}}, []string{"s1"}, true},
	}
	n := 0
	for _, step := range steps {
		s.daemon.send(step.msg)
		taken(t, s.daemon)
		w := writes(s.machine)
		if step.written {
			n++
		}
		if len(w) != n {
			t.Fatalf("%s: written %d time(s), want %d", step.what, len(w), n)
		}
		if got := ids(w[n-1]); step.written && !equalStrings(got, step.ids) {
			t.Fatalf("%s: written %v", step.what, got)
		}
	}
	// The work as it went, written with its status.
	l, _ := s.kept().([]any)
	if _, ok := l[0].(map[string]any)["work"]; ok {
		t.Fatalf("out of work: %v", l[0])
	}
}

func equalStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// A gasho-daemon that goes while a change waits to be written writes the latest list: gasho-hub started again tells
// it while the working server is offline. One that connects again writes what it has, and nothing is left to write.
func TestTheLatestListIsWrittenAsTheGashoDaemonGoesAndShownOnceGashoHubRestarts(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.registered("1.92.0")
	writes := h.watchWrites()
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "idle", 1)}})
	daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{writtenSession("s1", "idle", 2)}})
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{writtenSession("s1", "idle", 3)}})
	taken(t, daemon)
	if w := writes(machine); len(w) != 1 || contextOf(w[0])["s1"].(map[string]any)["percent"] != float64(1) {
		t.Fatalf("before it goes: %v", w)
	}
	daemon.c.Close(websocket.StatusNormalClosure, "")
	for {
		if m := browser.next("machine")["machine"].(map[string]any); m["connected"] == false {
			break
		}
	}
	if w := writes(machine); len(w) != 2 || contextOf(w[1])["s1"].(map[string]any)["percent"] != float64(3) {
		t.Fatalf("as it goes: %v", w)
	}

	h.restart()
	later, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	m := later.next("snapshot")["machines"].([]any)[0].(map[string]any)
	if c := contextOf(m["sessions"]); m["connected"] != false || c["s1"].(map[string]any)["percent"] != float64(3) {
		t.Fatalf("restarted: %v", m)
	}
}
