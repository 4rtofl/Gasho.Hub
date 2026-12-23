// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

// The questions with `screen` (docs/senju.md): made by the Gasho server of what it knows before the browsers are told
// them, and the person's leave recorded only of the Senju and the level they were told.

// asksHub is a working server whose gasho-daemon handles the Senjus, a Senju "desktop" connected, a browser that takes
// the whole machine and one that takes machine.sessions. how is how the gasho-daemon tells its sessions.
type asksHub struct {
	t       *testing.T
	h       *hubT
	how     string
	machine string
	daemon  *peer
	whole   *peer
	differ  *peer
	senju   *peer
	device  string
	rid     int
}

// eachWay runs a test with the sessions told whole (sessions), and only those that changed (sessions.changed).
func eachWay(t *testing.T, test func(t *testing.T, a *asksHub)) {
	for _, how := range []string{"sessions", "sessions.changed"} {
		t.Run(how, func(t *testing.T) { test(t, startAsks(t, how)) })
	}
}

func startAsks(t *testing.T, how string) *asksHub {
	t.Helper()
	h := start(t)
	machine, daemon, whole, cookie := h.senjuDaemon()
	differ, err := h.dial("/ws/client", http.Header{"Cookie": {cookie}})
	if err != nil {
		t.Fatal(err)
	}
	differ.next("snapshot")
	differ.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	differ.send(map[string]any{"type": "ping"})
	differ.next("pong")
	id, token := h.pairSenju("desktop")
	a := &asksHub{t: t, h: h, how: how, machine: machine, daemon: daemon, whole: whole, differ: differ, device: id}
	a.senju = h.connectSenju(id, token, daemon)
	// The whole list a gasho-daemon tells first on every connection: s1 and s2, which ask nothing.
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{asking("s1"), asking("s2")}})
	a.shown()
	return a
}

// asking is a session of the working server with its questions.
func asking(id string, requests ...any) map[string]any {
	s := map[string]any{"sessionId": id, "cwd": "/home/rg", "name": "作業 " + id, "status": "waiting", "managed": true}
	if len(requests) > 0 {
		s["permissionRequests"] = requests
	}
	return s
}

// tell tells s1's session (the ones given, of id s1), with s2 as it was.
func (a *asksHub) tell(sessions ...any) {
	a.t.Helper()
	msg := map[string]any{"type": a.how, "sessions": sessions}
	if a.how == "sessions" {
		msg["sessions"] = append(append([]any{}, sessions...), asking("s2"))
	}
	a.daemon.send(msg)
}

// shown is the sessions both browsers are told next, by id: the same ones, each once.
func (a *asksHub) shown() map[string]map[string]any {
	a.t.Helper()
	list := a.whole.next("machine")["machine"].(map[string]any)["sessions"].([]any)
	diff := a.differ.next("machine.sessions")
	byID := map[string]map[string]any{}
	ids := []any{}
	for _, s := range list {
		m := s.(map[string]any)
		id := m["sessionId"].(string)
		if byID[id] != nil {
			a.t.Fatalf("%s told twice: %v", id, list)
		}
		byID[id] = m
		ids = append(ids, id)
	}
	if !reflect.DeepEqual(diff["ids"], ids) {
		a.t.Fatalf("machine.sessions: %v, machine: %v", diff["ids"], ids)
	}
	for _, s := range diff["sessions"].([]any) {
		if m := s.(map[string]any); !reflect.DeepEqual(m, byID[m["sessionId"].(string)]) {
			a.t.Fatalf("machine.sessions: %v, machine: %v", m, byID[m["sessionId"].(string)])
		}
	}
	return byID
}

// asked is s1's questions as both browsers are told them next.
func (a *asksHub) asked() []any {
	a.t.Helper()
	requests, _ := a.shown()["s1"]["permissionRequests"].([]any)
	return requests
}

// answer is the person's answer to a question of s1, relayed to the gasho-daemon, and its record's summary.
func (a *asksHub) answer(pid, decision string) string {
	a.t.Helper()
	a.rid++
	a.whole.send(map[string]any{"type": "permission.answer", "requestId": fmt.Sprintf("a%d", a.rid), "machine": a.machine,
		"sessionId": "s1", "permissionId": pid, "decision": decision})
	summary := ""
	for summary == "" {
		if e := a.whole.next("event")["event"].(map[string]any); e["event"] == "Gasho:permission.answer" {
			summary = e["summary"].(string)
		}
	}
	if got := a.daemon.next("permission.answer"); got["permissionId"] != pid || got["decision"] != decision {
		a.t.Fatalf("answer relayed: %v", got)
	}
	return summary
}

// refused is the kind of refusal of a command of s1 that names the question pid.
func (a *asksHub) refused(command map[string]any, pid string) string {
	a.t.Helper()
	a.rid++
	rid := fmt.Sprintf("r%d", a.rid)
	a.daemon.send(screenRequest(rid, "s1", a.device, command, pid))
	return refusedOf(a.t, a.daemon, rid)
}

// goes: a command of s1 that names the question pid reaches the Senju.
func (a *asksHub) goes(command map[string]any, pid string) {
	a.t.Helper()
	a.rid++
	rid := fmt.Sprintf("r%d", a.rid)
	a.daemon.send(screenRequest(rid, "s1", a.device, command, pid))
	passes(a.t, a.daemon, a.senju, rid)
}

// screenAsk is a question with `screen` as gasho-daemon asks it.
func screenAsk(pid, device, level string) map[string]any {
	return map[string]any{"id": pid, "toolName": "Gasho の画面の道具", "input": "", "at": 1765000000000,
		"summary": "desktopの画面を" + level, "always": "このセッションのあいだ",
		"screen": map[string]any{"device": device, "deviceName": "desktop", "level": level}}
}

// bash is a question of a tool of Claude Code's, which has no `screen`.
func bash(pid string) map[string]any {
	return map[string]any{"id": pid, "toolName": "Bash", "input": "{}", "at": 1765000000000, "summary": "npm test", "always": "Bash(npm test:*)"}
}

// with is a question with other fields.
func with(r map[string]any, fields map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range r {
		out[k] = v
	}
	for k, v := range fields {
		out[k] = v
	}
	return out
}

// 1: a question with `screen` is told with the Senju's registered name, the session that may operate it now and the
// Gasho server's words, whatever the rest of it says; the same question told again changes nothing.
func TestAScreenQuestionIsToldInTheGashoServersWords(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		question := func(level string) map[string]any {
			return map[string]any{
				"id": "p-" + level, "toolName": "AskUserQuestion", "input": "input", "at": 1765000000000, "summary": "ほかの文", "always": "Bash(npm test:*)",
				"questions": []any{map[string]any{"question": "どちらの色？", "options": []any{map[string]any{"label": "赤"}}}},
				"plan":      "計画", "unanswerable": "expired", "answerAsMessage": true, "later": "a field not known yet",
				"screen": map[string]any{"device": a.device, "deviceName": "ほかの名前", "level": level, "later": 1,
					"holder": map[string]any{"machine": "m", "sessionId": "s9", "name": "ほかのセッション"}},
			}
		}
		view := map[string]any{"id": "p-view", "toolName": "Gasho の画面の道具", "input": "", "at": float64(1765000000000),
			"summary": "desktopの画面を見る", "always": "このセッションのあいだ、画面を見る",
			"screen": map[string]any{"device": a.device, "deviceName": "desktop", "level": "view"}}
		operate := map[string]any{"id": "p-operate", "toolName": "Gasho の画面の道具", "input": "", "at": float64(1765000000000),
			"summary": "desktopの画面を操作する", "always": "このセッションのあいだ、画面を操作する",
			"screen": map[string]any{"device": a.device, "deviceName": "desktop", "level": "operate"}}
		a.tell(asking("s1", question("view"), question("operate")))
		if got := a.asked(); !reflect.DeepEqual(got, []any{view, operate}) {
			t.Fatalf("told: %v", got)
		}

		// The same again, and s2 changed: only s2 is told.
		a.tell(asking("s1", question("view"), question("operate")))
		changed := asking("s2")
		changed["status"] = "idle"
		a.daemon.send(map[string]any{"type": "sessions.changed", "sessions": []any{changed}})
		diff := a.differ.next("machine.sessions")
		if list := diff["sessions"].([]any); len(list) != 1 || field(list[0], "sessionId") != "s2" {
			t.Fatalf("told again: %v", diff)
		}
		a.whole.next("machine")

		// While s2 may operate the Senju, the question to operate it is whether to move that here; the one to view is
		// as it was.
		a.whole.send(map[string]any{"type": "screen.grant", "requestId": "g", "machine": a.machine, "sessionId": "s2", "device": a.device, "level": "operate"})
		a.daemon.next("screen.grant")
		s1 := asking("s1", question("view"), question("operate"))
		s1["status"] = "busy"
		a.tell(s1)
		operate["summary"] = "desktopの画面を操作する（いまは「作業 s2」が操作できます）"
		operate["always"] = "このセッションのあいだ、画面を操作する（ほかのセッションから移す）"
		operate["screen"] = map[string]any{"device": a.device, "deviceName": "desktop", "level": "operate",
			"holder": map[string]any{"machine": a.machine, "sessionId": "s2", "name": "作業 s2"}}
		if got := a.asked(); !reflect.DeepEqual(got, []any{view, operate}) {
			t.Fatalf("told while s2 operates: %v", got)
		}
	})
}

// 2: a question whose Senju is not registered, or whose level is none there is, is not told; the others are.
func TestAScreenQuestionOfAnUnknownSenjuOrLevelIsNotTold(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		a.tell(asking("s1",
			screenAsk("p1", "not registered", "view"),
			screenAsk("p2", a.machine, "view"),
			screenAsk("p3", a.device, "everything"),
			with(screenAsk("p4", a.device, "view"), map[string]any{"screen": map[string]any{"device": a.device}}),
			with(screenAsk("p5", a.device, "view"), map[string]any{"screen": a.device}),
			bash("p6"),
			screenAsk("p7", a.device, "view"),
		))
		got := a.asked()
		if len(got) != 2 || field(got[0], "id") != "p6" || field(got[1], "id") != "p7" {
			t.Fatalf("told: %v", got)
		}
		for _, pid := range []string{"p1", "p2", "p3", "p4", "p5"} {
			a.answer(pid, "always")
		}
		if kind := a.refused(screenshot, ""); kind != "notAllowed" {
			t.Fatalf("a question not told: %q", kind)
		}
	})
}

// 3: of the sessions of one id, and of the questions of one id in a session, the first one only is told, and an answer
// is to that one.
func TestOfOneIDTheFirstSessionAndTheFirstQuestionAreTold(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		first := asking("s1", bash("p1"), screenAsk("p1", a.device, "operate"), screenAsk("p2", a.device, "view"), bash("p2"))
		second := asking("s1", screenAsk("p1", a.device, "operate"), bash("p2"))
		a.tell(first, second)
		got := a.asked()
		if len(got) != 2 || !reflect.DeepEqual(got[0], decoded(bash("p1"))) || field(got[1], "id") != "p2" || field(field(got[1], "screen"), "level") != "view" {
			t.Fatalf("told: %v", got)
		}
		a.answer("p1", "always")
		if kind := a.refused(click, "p1"); kind != "notAllowed" {
			t.Fatalf("the question told has no screen: %q", kind)
		}
		a.answer("p2", "always")
		a.goes(screenshot, "")
		if kind := a.refused(click, ""); kind != "notAllowed" {
			t.Fatalf("the question told is to view: %q", kind)
		}
	})
}

// 4: an answer gives no leave once the question asks for another Senju, another level, or a screen where it asked for
// none, since it was first told; nor when it is as it was again.
func TestAnAnswerGivesNoLeaveOnceTheQuestionsScreenChanged(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		laptop, token := a.h.pairSenju("laptop")
		a.h.connectSenju(laptop, token, a.daemon)
		steps := []struct {
			name          string
			before, after map[string]any
		}{
			{"a screen added", bash("p1"), screenAsk("p1", a.device, "operate")},
			{"another Senju", screenAsk("p2", laptop, "operate"), screenAsk("p2", a.device, "operate")},
			{"another level", screenAsk("p3", a.device, "view"), screenAsk("p3", a.device, "operate")},
		}
		for _, s := range steps {
			a.tell(asking("s1", s.before))
			a.asked()
			a.tell(asking("s1", s.after))
			a.asked()
			for _, decision := range []string{"allow", "always"} {
				summary := a.answer(s.after["id"].(string), decision)
				if strings.Contains(summary, "画面の許可") {
					t.Fatalf("%s: recorded as leave: %s", s.name, summary)
				}
			}
			if kind := a.refused(click, s.after["id"].(string)); kind != "notAllowed" {
				t.Fatalf("%s: %q", s.name, kind)
			}
		}
		// To another level and back.
		for _, level := range []string{"operate", "view", "operate"} {
			a.tell(asking("s1", screenAsk("p4", a.device, level)))
			a.asked()
		}
		a.answer("p4", "allow")
		if kind := a.refused(click, "p4"); kind != "notAllowed" {
			t.Fatalf("changed and back: %q", kind)
		}
		// Asked anew, as gasho-daemon does once it is refused, it is answered as ever.
		a.tell(asking("s1", screenAsk("p5", a.device, "operate")))
		a.asked()
		a.answer("p5", "allow")
		a.goes(click, "p5")
	})
}

// 5: a question as gasho-daemon asks it is answered "allow" (one command) and "always" (the session's, of its level),
// by a browser that says nothing of what it showed; "deny" takes back an "allow" not used yet.
func TestAScreenQuestionIsAnsweredOnceOrForTheSession(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		a.tell(asking("s1", screenAsk("p1", a.device, "operate")))
		a.asked()
		a.answer("p1", "allow")
		a.goes(click, "p1")
		if kind := a.refused(click, "p1"); kind != "notAllowed" {
			t.Fatalf("allow twice: %q", kind)
		}
		a.answer("p1", "allow")
		a.answer("p1", "deny")
		if kind := a.refused(click, "p1"); kind != "notAllowed" {
			t.Fatalf("denied after: %q", kind)
		}

		a.tell(asking("s1", screenAsk("p2", a.device, "view")))
		a.asked()
		a.answer("p2", "always")
		a.goes(screenshot, "")
		a.goes(screenshot, "")
		if kind := a.refused(click, ""); kind != "notAllowed" {
			t.Fatalf("operating on a leave to view: %q", kind)
		}

		a.tell(asking("s1", screenAsk("p3", a.device, "operate")))
		a.asked()
		a.answer("p3", "always")
		a.goes(click, "")
		a.goes(click, "")
	})
}

// 5: a question open for long is answered as ever, however many others were asked meanwhile, and so is one asked after
// them.
func TestAScreenQuestionOpenForLongIsStillAnswered(t *testing.T) {
	a := startAsks(t, "sessions")
	open := screenAsk("p1", a.device, "operate")
	a.tell(asking("s1", open))
	a.asked()
	for i := range 6 {
		requests := []any{open}
		for j := range 400 {
			requests = append(requests, bash(fmt.Sprintf("b%d-%d", i, j)))
		}
		a.tell(asking("s1", requests...))
		if got := a.asked(); len(got) != 401 {
			t.Fatalf("told: %d", len(got))
		}
	}
	a.answer("p1", "allow")
	a.goes(click, "p1")
	a.tell(asking("s1", screenAsk("p2", a.device, "view")))
	a.asked()
	a.answer("p2", "allow")
	a.goes(screenshot, "p2")
}

// 5: a question still open once its gasho-daemon connects again is answered as ever, from when it was told again on that
// connection; before that, the one kept of the connection before gives no leave.
func TestAScreenQuestionStillOpenIsAnsweredOnceItsGashoDaemonConnectsAgain(t *testing.T) {
	h := start(t)
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "ubuntu"}, nil)
	_, headers, _ := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "iPhone"}, nil)
	browser, err := h.dial("/ws/client", http.Header{"Cookie": {strings.Split(headers.Get("Set-Cookie"), ";")[0]}})
	if err != nil {
		t.Fatal(err)
	}
	browser.next("snapshot")
	id, token := h.pairSenju("desktop")
	connect := func() *peer {
		daemon, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.91.0"})
		daemon.next("welcome")
		h.daemonKnowsSenju(daemon)
		return daemon
	}
	answer := func(daemon *peer, rid string) {
		browser.send(map[string]any{"type": "permission.answer", "requestId": rid, "machine": m["deviceId"], "sessionId": "s1", "permissionId": "p1", "decision": "allow"})
		daemon.next("permission.answer")
	}
	sessions := map[string]any{"type": "sessions", "sessions": []any{asking("s1", screenAsk("p1", id, "view"))}}
	daemon := connect()
	senju := h.connectSenju(id, token, browser)
	daemon.send(sessions)
	for len(browser.next("machine")["machine"].(map[string]any)["sessions"].([]any)) == 0 {
	}
	daemon.c.Close(websocket.StatusNormalClosure, "")
	for browser.next("machine")["machine"].(map[string]any)["connected"] != false {
	}

	daemon = connect()
	answer(daemon, "a")
	daemon.send(screenRequest("r1", "s1", id, screenshot, "p1"))
	if kind := refusedOf(t, daemon, "r1"); kind != "notAllowed" {
		t.Fatalf("not told on this connection: %q", kind)
	}
	daemon.send(sessions)
	// Taken before what the browser sends next: the same list tells it nothing.
	daemon.send(screenRequest("r2", "s1", id, screenshot, "p1"))
	if kind := refusedOf(t, daemon, "r2"); kind != "notAllowed" {
		t.Fatalf("not answered since: %q", kind)
	}
	answer(daemon, "b")
	daemon.send(screenRequest("r3", "s1", id, screenshot, "p1"))
	passes(t, daemon, senju, "r3")
}

// 6: the questions with no `screen` reach the browsers as they came.
func TestTheQuestionsWithNoScreenAreToldAsTheyCame(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		requests := []any{
			bash("p1"),
			map[string]any{"id": "p2", "toolName": "AskUserQuestion", "input": "{}", "at": 1000.5, "summary": "どちら？", "answerAsMessage": true, "later": map[string]any{"a": []any{1, nil}},
				"questions": []any{map[string]any{"question": "どちら？", "header": "色", "multiSelect": false, "options": []any{map[string]any{"label": "赤 <b>"}}}}},
			map[string]any{"id": "p3", "toolName": "AskUserQuestion", "input": "{}", "at": 1000, "unanswerable": "expired"},
			map[string]any{"id": "p4", "toolName": "ExitPlanMode", "input": "{}", "at": 1000, "plan": "# 計画\n1. する"},
			with(bash("p5"), map[string]any{"screen": nil}),
			map[string]any{"toolName": "a question of before, without its id"},
			map[string]any{"toolName": "a question of before, without its id"},
		}
		// Two sessions' questions of one id (Codex counts its own in each of its servers) are two questions.
		s2 := asking("s2", bash("p1"))
		s2["status"] = "busy"
		a.daemon.send(map[string]any{"type": a.how, "sessions": []any{asking("s1", requests...), s2}})
		shown := a.shown()
		if got := shown["s1"]; !reflect.DeepEqual(got["permissionRequests"], decoded(requests)) {
			t.Fatalf("told: %v", got["permissionRequests"])
		}
		if got := shown["s2"]; !reflect.DeepEqual(got["permissionRequests"], decoded([]any{bash("p1")})) {
			t.Fatalf("told of s2: %v", got["permissionRequests"])
		}
		if summary := a.answer("p1", "allow"); !strings.HasPrefix(summary, "[allow] Bash npm test (by ") {
			t.Fatalf("recorded: %s", summary)
		}
	})
}

// 7: the leave an answer gives is kept among the operations as leave for the screen, with the Senju's name and the
// level, for the browsers that connect later too.
func TestTheLeaveForAScreenIsKeptAmongTheOperations(t *testing.T) {
	eachWay(t, func(t *testing.T, a *asksHub) {
		a.tell(asking("s1", screenAsk("p1", a.device, "view"), screenAsk("p2", a.device, "operate")))
		a.asked()
		want := map[string]bool{}
		for _, s := range []struct{ pid, decision, summary string }{
			{"p1", "allow", "[allow] 画面の許可 desktopの画面を見る (by "},
			{"p2", "always", "[always] 画面の許可 desktopの画面を操作する (by "},
		} {
			got := a.answer(s.pid, s.decision)
			if !strings.HasPrefix(got, s.summary) {
				t.Fatalf("recorded: %s", got)
			}
			want[got] = true
		}
		// One that gives no leave is not told as leave.
		if got := a.answer("p1", "deny"); !strings.HasPrefix(got, "[deny] ") || strings.Contains(got, "画面の許可") {
			t.Fatalf("refused: %s", got)
		}
		_, headers, _ := a.h.post("/api/pair", map[string]any{"code": a.h.code(), "kind": "browser", "name": "iPad"}, nil)
		later, err := a.h.dial("/ws/client", http.Header{"Cookie": {strings.Split(headers.Get("Set-Cookie"), ";")[0]}})
		if err != nil {
			t.Fatal(err)
		}
		for _, e := range later.next("snapshot")["operations"].([]any) {
			delete(want, e.(map[string]any)["summary"].(string))
		}
		if len(want) != 0 {
			t.Fatalf("not among the operations: %v", want)
		}
	})
}

// decoded is a value as it is once sent as JSON and read.
func decoded(v any) any {
	b, _ := json.Marshal(v)
	var out any
	json.Unmarshal(b, &out)
	return out
}
