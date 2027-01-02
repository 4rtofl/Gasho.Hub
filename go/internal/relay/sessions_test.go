// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"net/http"
	"reflect"
	"testing"
	"time"

	"go.laravel.com/db"
)

// The sessions that changed, from a gasho-daemon (docs/sessions.md, 4rtofl/Gasho.Epic#927).

// sessionsHub is a gasho-hub with a working server, a browser that takes the whole machine and one that takes
// machine.sessions.
type sessionsHub struct {
	h       *hubT
	machine string
	daemon  *peer
	whole   *peer
	differ  *peer
	// cookie is the browsers' one, to connect again with.
	cookie string
}

func startSessions(t *testing.T) *sessionsHub {
	t.Helper()
	h := start(t)
	machine, daemon, whole, cookie := h.registered("1.92.0")
	differ, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	differ.next("snapshot")
	differ.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	differ.send(map[string]any{"type": "ping"})
	differ.next("pong")
	return &sessionsHub{h: h, machine: machine, daemon: daemon, whole: whole, differ: differ, cookie: cookie}
}

// kept is the list of the working server kept in hub.db.
func (s *sessionsHub) kept() any {
	s.h.t.Helper()
	text, err := db.SelectOne[string](s.h.ctx, "SELECT sessions FROM machines WHERE id = ?", s.machine)
	if err != nil {
		s.h.t.Fatal(err)
	}
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		s.h.t.Fatal(err)
	}
	return v
}

// asked is how many times the gasho-daemon was asked for the whole list (sessions.get) in what it was sent before the
// answer to a message of its own (a worktree.name refused, which tells nothing to the browsers).
func asked(t *testing.T, daemon *peer) int {
	t.Helper()
	daemon.send(map[string]any{"type": "worktree.name", "requestId": "z", "path": 1, "name": "a"})
	n := 0
	for m := daemon.next(""); m["type"] != "worktree.name.result"; m = daemon.next("") {
		if m["type"] == "sessions.get" {
			n++
		}
	}
	return n
}

// changedOf is the sessions.changed a gasho-daemon sends for a list after the one before: the sessions added or
// changed, and the ids when the order or the set changed.
func changedOf(before, after []any) map[string]any {
	old := map[string]string{}
	var idsBefore, ids []any
	for _, s := range before {
		b, _ := json.Marshal(s)
		old[s.(map[string]any)["sessionId"].(string)] = string(b)
		idsBefore = append(idsBefore, s.(map[string]any)["sessionId"])
	}
	sessions := []any{}
	for _, s := range after {
		sid := s.(map[string]any)["sessionId"].(string)
		ids = append(ids, sid)
		if b, _ := json.Marshal(s); old[sid] != string(b) {
			sessions = append(sessions, s)
		}
	}
	msg := map[string]any{"type": "sessions.changed", "sessions": sessions}
	if !reflect.DeepEqual(ids, idsBefore) {
		msg["ids"] = ids
	}
	return msg
}

// sameStarts is v as JSON, each work's startedAt (the time gasho-hub first saw it) given as the how manyth start of
// work it is: two gasho-hubs told the same lists at about the same times tell the same.
func sameStarts(v any, starts map[float64]int) string {
	var walk func(v any) any
	walk = func(v any) any {
		switch x := v.(type) {
		case map[string]any:
			out := map[string]any{}
			for k, e := range x {
				if at, ok := e.(float64); ok && k == "startedAt" {
					if _, seen := starts[at]; !seen {
						starts[at] = len(starts)
					}
					out[k] = starts[at]
					continue
				}
				out[k] = walk(e)
			}
			return out
		case []any:
			out := make([]any, len(x))
			for i, e := range x {
				out[i] = walk(e)
			}
			return out
		}
		return v
	}
	b, _ := json.Marshal(walk(v))
	return string(b)
}

func TestAGashoDaemonIsToldRightAfterItsWelcomeThatItMayTellOnlyTheSessionsThatChanged(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	daemon, _ := h.dial("/ws/daemon", nil)
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.92.0"})
	daemon.next("welcome")
	// plugin.hub too: it relays the daemon parts' hub.call (4rtofl/Gasho.Hub#335).
	if got := daemon.next(""); got["type"] != "hub.features" || !reflect.DeepEqual(got["features"], []any{"sessions.changed", "plugin.hub"}) {
		t.Fatalf("after the welcome: %v", got)
	}
}

// What a gasho-hub takes of the sessions that changed is what it takes of the whole list: what the browsers are told
// (machine.sessions and machine, of the same sessionsSeq), the copy in hub.db (not written for the tokens alone), and
// the start of each work. A session left out (without its cwd) stays left out without the whole list being asked for,
// and takes its place once it is told with its fields.
func TestTheSessionsThatChangedMakeTheSameListAsTheWholeOne(t *testing.T) {
	whole, changed := startSessions(t), startSessions(t)
	session := func(id, status string, at, tokens int) map[string]any {
		return map[string]any{"sessionId": id, "cwd": "/x/" + id, "status": status, "lastActivityAt": at,
			"tokens": map[string]any{"input": tokens, "output": tokens, "cacheWrite": 0, "cacheRead": 0}}
	}
	bad := map[string]any{"sessionId": "bad", "status": "idle"}
	fixed := map[string]any{"sessionId": "bad", "cwd": "/x/bad", "status": "idle"}
	steps := [][]any{
		{session("s1", "idle", 1, 1), session("s2", "idle", 1, 1), bad},
		// Into work; its lastActivityAt alone.
		{session("s1", "busy", 2, 1), session("s2", "idle", 1, 1), bad},
		{session("s1", "busy", 3, 1), session("s2", "idle", 1, 1), bad},
		// The tokens alone (not written to hub.db).
		{session("s1", "busy", 3, 5), session("s2", "idle", 1, 1), bad},
		// Added in front, and the same list again (nothing told).
		{session("s3", "idle", 4, 0), session("s1", "busy", 3, 5), session("s2", "idle", 1, 1), bad},
		{session("s3", "idle", 4, 0), session("s1", "busy", 3, 5), session("s2", "idle", 1, 1), bad},
		// The same work waiting, and another started.
		{session("s3", "idle", 4, 0), session("s1", "waiting", 5, 6), session("s2", "busy", 5, 1), bad},
		// Gone, and another order.
		{session("s1", "waiting", 5, 6), session("s3", "idle", 4, 0), bad},
		// Told with its fields, and without them again; its work's end.
		{session("s1", "waiting", 5, 6), session("s3", "idle", 4, 0), fixed},
		{session("s1", "idle", 6, 7), session("s3", "idle", 4, 0), bad},
	}
	starts := []map[float64]int{{}, {}}
	var before []any
	var last map[string]any
	for i, list := range steps {
		// Each work starts at a time of its own.
		time.Sleep(2 * time.Millisecond)
		whole.daemon.send(map[string]any{"type": "sessions", "sessions": list})
		if i == 0 {
			changed.daemon.send(map[string]any{"type": "sessions", "sessions": list})
		} else {
			changed.daemon.send(changedOf(before, list))
		}
		same := reflect.DeepEqual(before, list)
		before = list
		if same {
			continue
		}
		var told [2][3]string
		for j, s := range []*sessionsHub{whole, changed} {
			diff := s.differ.next("machine.sessions")
			delete(diff, "machine")
			m := s.whole.next("machine")["machine"].(map[string]any)
			last = m
			told[j] = [3]string{
				sameStarts(diff, starts[j]),
				sameStarts(map[string]any{"sessionsSeq": m["sessionsSeq"], "sessions": m["sessions"]}, starts[j]),
				sameStarts(s.kept(), starts[j]),
			}
		}
		if told[0] != told[1] {
			t.Fatalf("step %d:\nwhole   %v\nchanged %v", i, told[0], told[1])
		}
	}
	if n := asked(t, changed.daemon); n != 0 {
		t.Fatalf("asked for the whole list %d time(s)", n)
	}
	// The last list told, the 9th taken, without the session left out.
	var ids []any
	for _, s := range last["sessions"].([]any) {
		ids = append(ids, s.(map[string]any)["sessionId"])
	}
	if last["sessionsSeq"] != float64(9) || !reflect.DeepEqual(ids, []any{"s1", "s3"}) {
		t.Fatalf("last: %v %v", last["sessionsSeq"], ids)
	}
}

// What changed that cannot be applied to the list (a session of its ids not known, a session added without the ids, or
// nothing told yet on the connection) leaves the list as it is and asks for the whole list once; what changed that is
// told until the whole list comes is not applied, and once it came, what changed is applied again.
func TestAGashoDaemonIsAskedForTheWholeListWhenWhatChangedCannotBeApplied(t *testing.T) {
	s := startSessions(t)
	session := func(id, status string) map[string]any {
		return map[string]any{"sessionId": id, "cwd": "/x", "status": status}
	}
	told := func(seq float64, ids ...any) {
		t.Helper()
		diff := s.differ.next("machine.sessions")
		if diff["seq"] != seq || !reflect.DeepEqual(diff["ids"], ids) {
			t.Fatalf("machine.sessions: %v, want %v %v", diff, seq, ids)
		}
		if m := s.whole.next("machine")["machine"].(map[string]any); m["sessionsSeq"] != seq || len(m["sessions"].([]any)) != len(ids) {
			t.Fatalf("machine: %v", m)
		}
	}

	// Nothing told yet on this connection: asked once, however many come.
	s.daemon.send(map[string]any{"type": "sessions.changed", "ids": []any{"s1"}, "sessions": []any{session("s1", "idle")}})
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{session("s1", "busy")}})
	if n := asked(t, s.daemon); n != 1 {
		t.Fatalf("asked %d time(s)", n)
	}
	s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle"), session("s2", "idle")}})
	told(1, "s1", "s2")
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{session("s2", "busy")}})
	told(2, "s1", "s2")

	// A session of the ids neither told nor known: the list stays, and what comes until the whole list does is not
	// applied (its sessionsSeq is the next of the list before).
	s.daemon.send(map[string]any{"type": "sessions.changed", "ids": []any{"s1", "s9", "s2"}, "sessions": []any{}})
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{session("s1", "busy")}})
	if n := asked(t, s.daemon); n != 1 {
		t.Fatalf("asked %d time(s)", n)
	}
	s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle"), session("s9", "idle"), session("s2", "busy")}})
	told(3, "s1", "s9", "s2")
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{session("s9", "busy")}})
	told(4, "s1", "s9", "s2")

	// A session added without the ids, and what is not a list: asked again each time, once.
	s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{session("s7", "idle")}})
	if n := asked(t, s.daemon); n != 1 {
		t.Fatalf("asked %d time(s)", n)
	}
	s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle"), session("s7", "idle")}})
	told(5, "s1", "s7")
	s.daemon.send(map[string]any{"type": "sessions.changed", "ids": "s1", "sessions": []any{}})
	if n := asked(t, s.daemon); n != 1 {
		t.Fatalf("asked %d time(s)", n)
	}
	s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{session("s1", "idle"), session("s7", "idle")}})
	s.daemon.send(map[string]any{"type": "sessions.changed", "ids": []any{"s7", "s1"}, "sessions": []any{}})
	told(6, "s7", "s1")

	// Applied: nothing asked.
	if n := asked(t, s.daemon); n != 0 {
		t.Fatalf("asked %d time(s)", n)
	}
}

// A session whose sandbox cannot start (sandboxProblem, docs/sessions.md, 4rtofl/Gasho.Epic#1841).

// sandboxSession is a Codex session, with its sandboxProblem unless it is nil.
func sandboxSession(id string, problem map[string]any) map[string]any {
	s := map[string]any{"sessionId": id, "cwd": "/x/" + id, "agent": "codex", "status": "idle"}
	if problem != nil {
		s["sandboxProblem"] = problem
	}
	return s
}

func bwrapProblem() map[string]any {
	return map[string]any{"kind": "bwrap", "detail": "bwrap: loopback: Failed RTM_NEWADDR: Operation not permitted"}
}

// toldSandbox checks what the two browsers are told next: the whole list to the one that takes the machine, and only
// the session that changed to the one that takes machine.sessions, each just as the gasho-daemon told it.
func (s *sessionsHub) toldSandbox(what string, list, changed []any) {
	s.h.t.Helper()
	if m := s.whole.next("machine")["machine"].(map[string]any); !reflect.DeepEqual(m["sessions"], list) {
		s.h.t.Fatalf("%s: machine: %v, want %v", what, m["sessions"], list)
	}
	if d := s.differ.next("machine.sessions"); !reflect.DeepEqual(d["sessions"], changed) {
		s.h.t.Fatalf("%s: machine.sessions: %v, want %v", what, d["sessions"], changed)
	}
}

// A sandboxProblem is told to the browsers as the gasho-daemon told it, of either kind, with its detail or without, in
// the whole list and in the sessions that changed; once it is gone, the session is told without it.
func TestASandboxProblemIsToldToTheBrowsersAsTheGashoDaemonToldIt(t *testing.T) {
	for _, c := range []struct {
		name    string
		problem map[string]any
	}{
		{"bwrap", bwrapProblem()},
		{"setup", map[string]any{"kind": "setup", "detail": "codex-linux-sandbox: not found"}},
		{"setup without detail", map[string]any{"kind": "setup"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := startSessions(t)
			other := sandboxSession("s2", nil)
			with, without := sandboxSession("s1", c.problem), sandboxSession("s1", nil)

			s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{with, other}})
			s.toldSandbox("sessions, with it", []any{with, other}, []any{with, other})
			s.daemon.send(map[string]any{"type": "sessions", "sessions": []any{without, other}})
			s.toldSandbox("sessions, gone", []any{without, other}, []any{without})
			s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{with}})
			s.toldSandbox("sessions.changed, with it", []any{with, other}, []any{with})
			s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{without}})
			s.toldSandbox("sessions.changed, gone", []any{without, other}, []any{without})
			if n := asked(t, s.daemon); n != 0 {
				t.Fatalf("asked for the whole list %d time(s)", n)
			}
		})
	}
}

// A sandboxProblem that comes or goes is a change of a session's details: written to hub.db once the time is up, not at
// once. A browser that connects again is told the list as it is now, and so is one that connects once gasho-hub
// started again, from hub.db, while the working server is offline.
func TestASandboxProblemThatComesOrGoesIsKeptInHubDBAndToldOnceConnectedAgain(t *testing.T) {
	with, without := sandboxSession("s1", bwrapProblem()), sandboxSession("s1", nil)
	for _, c := range []struct {
		name          string
		before, after map[string]any
	}{
		{"comes", without, with},
		{"goes", with, without},
	} {
		t.Run(c.name, func(t *testing.T) {
			s := startSessions(t)
			before, after := []any{c.before}, []any{c.after}
			s.daemon.send(map[string]any{"type": "sessions", "sessions": before})
			s.toldSandbox("before", before, before)
			s.daemon.send(map[string]any{"type": "sessions.changed", "sessions": after})
			s.toldSandbox("after", after, after)

			if got := s.kept(); !reflect.DeepEqual(got, before) {
				t.Fatalf("written at once: %v", got)
			}
			s.h.hub.SessionsWriteTimeUp()
			if got := s.kept(); !reflect.DeepEqual(got, after) {
				t.Fatalf("hub.db: %v, want %v", got, after)
			}

			again := func(what string, connected bool) {
				t.Helper()
				browser, err := s.h.dial("/ws/client", http.Header{"Cookie": {s.cookie}})
				if err != nil {
					t.Fatal(err)
				}
				m := browser.next("snapshot")["machines"].([]any)[0].(map[string]any)
				if m["connected"] != connected || !reflect.DeepEqual(m["sessions"], after) {
					t.Fatalf("%s: %v, want %v", what, m, after)
				}
			}
			again("connected again", true)
			s.h.restart()
			again("gasho-hub started again", false)
		})
	}
}
