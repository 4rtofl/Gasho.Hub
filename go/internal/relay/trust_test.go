// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// trusting is a session that asks whether to trust the folders of two of its subtasks (4rtofl/Gasho.Epic#2185), on a
// working server with one that does not.
func (h *hubT) trusting() (machine string, daemon, browser *peer, cookie string) {
	h.t.Helper()
	machine, daemon, browser, cookie = h.registered("1.180.0")
	ask := func(id, name, folder string) any {
		return map[string]any{"id": id, "name": name, "folder": folder, "warnings": []any{"It can run commands."}, "at": 1798700000000}
	}
	session := map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "title": "指示"}
	asks := []any{ask("t1", "画面の直し", "/repos/Gasho.GPUI"), ask("t2", "調べもの", "/repos/Gasho.Daemon")}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		changed(session, map[string]any{"trustRequests": asks}), changed(session, map[string]any{"sessionId": "s2"})}})
	m := browser.next("machine")["machine"].(map[string]any)
	if got := asJSON(m["sessions"].([]any)[0].(map[string]any)["trustRequests"]); got != asJSON(asks) {
		h.t.Fatalf("what is asked, as the screens are told: %s", got)
	}
	return machine, daemon, browser, cookie
}

// trustFolder is the person's answer to one of the requests of s1, with fields changed.
func trustFolder(rid, machine string, more map[string]any) map[string]any {
	return changed(map[string]any{"type": "session.trustFolder", "requestId": rid, "machine": machine,
		"sessionId": "s1", "trustRequest": "t1", "trust": true}, more)
}

// says is an app that says what it takes (features), once the relay has taken it.
func (p *peer) says(features ...any) {
	p.t.Helper()
	p.send(map[string]any{"type": "features", "features": append([]any{}, features...)})
	p.notSent("app.features")
}

// leaves closes an app's connection, and returns once the relay has let it go.
func (h *hubT) leaves(p *peer) {
	h.t.Helper()
	before := h.hub.Pages()
	p.c.CloseNow()
	for end := time.Now().Add(5 * time.Second); h.hub.Pages() == before; time.Sleep(time.Millisecond) {
		if time.Now().After(end) {
			h.t.Fatal("the page is still connected")
		}
	}
}

// What the person answers reaches the gasho-daemon as it is, and what gasho-daemon answers the screen that sent it
// alone: the id of the subtask's session, or why there is none.
func TestTheAnswerToATrustRequestIsRelayedAndAnswered(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.trusting()
	phone := h.browserOf(cookie)
	for i, c := range []struct {
		request string
		trust   bool
		result  map[string]any
	}{
		{"t1", true, map[string]any{"ok": true, "sessionId": "s9"}},
		{"t2", false, map[string]any{"ok": true}},
		// Whether that one is still asked is gasho-daemon's to say.
		{"t0", true, map[string]any{"ok": false, "error": "この確認は、もう終わっています。"}},
	} {
		rid := fmt.Sprint(i)
		browser.send(trustFolder(rid, machine, map[string]any{"trustRequest": c.request, "trust": c.trust}))
		got := daemon.next("session.trustFolder")
		if got["requestId"] == rid {
			t.Fatalf("relayed with the browser's own request id: %v", got)
		}
		want := map[string]any{"type": "session.trustFolder", "requestId": got["requestId"], "sessionId": "s1", "trustRequest": c.request, "trust": c.trust}
		if asJSON(got) != asJSON(want) {
			t.Fatalf("relayed: %v, not %v", got, want)
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": got["requestId"], "result": c.result})
		if r := browser.next("command.result"); r["requestId"] != rid || asJSON(r["result"]) != asJSON(c.result) {
			t.Fatalf("answered: %v", r)
		}
	}
	phone.notSent("command.result")
}

// An answer without one of its fields, or with one of another type, is refused and does not reach gasho-daemon; nor
// does one to a session that asks nothing.
func TestAnAnswerToATrustRequestThatIsNotAsExpectedIsRefused(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.trusting()
	const session, request, trust = "セッションの指定が正しくありません。", "フォルダーを信頼するかの確認の指定が正しくありません。", "信頼の指定が正しくありません。"
	const none = "このセッションに、フォルダーを信頼するかの確認はありません。"
	for i, c := range []struct {
		more map[string]any
		why  string
	}{
		{map[string]any{"sessionId": absent}, session},
		{map[string]any{"sessionId": nil}, session},
		{map[string]any{"sessionId": ""}, session},
		{map[string]any{"sessionId": 1}, session},
		{map[string]any{"trustRequest": absent}, request},
		{map[string]any{"trustRequest": nil}, request},
		{map[string]any{"trustRequest": ""}, request},
		{map[string]any{"trustRequest": []any{"t1"}}, request},
		{map[string]any{"trustRequest": strings.Repeat("t", 101)}, request},
		{map[string]any{"trust": absent}, trust},
		{map[string]any{"trust": nil}, trust},
		{map[string]any{"trust": "true"}, trust},
		{map[string]any{"trust": 1}, trust},
		{map[string]any{"sessionId": "s2"}, none},
		{map[string]any{"sessionId": "gone"}, none},
	} {
		rid := fmt.Sprint(i)
		browser.send(trustFolder(rid, machine, c.more))
		if e := refusal(t, browser, rid); e != c.why {
			t.Errorf("%v: %v", c.more, e)
		}
	}
	daemonNotSent(t, daemon, "session.trustFolder")
}

// Only a registered browser answers, as it is with the other operations of a session: one that is not registered, one
// whose registration was revoked and a working server are not heard.
func TestAnAnswerToATrustRequestIsTakenFromARegisteredBrowserOnly(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.trusting()
	_, headers, paired := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "lost"}, nil)
	cookie := strings.Split(headers.Get("Set-Cookie"), ";")[0]
	commands := []map[string]any{
		{"type": "session.rename", "requestId": "a", "machine": machine, "sessionId": "s1", "name": "x"},
		trustFolder("b", machine, nil),
	}
	// Its connection may be closed by then.
	try := func(p *peer) {
		for _, cmd := range commands {
			b, _ := json.Marshal(cmd)
			_ = p.c.Write(context.Background(), websocket.MessageText, b)
		}
	}

	stranger, err := h.dial("/ws/client", nil)
	if err != nil {
		t.Fatal(err)
	}
	try(stranger)
	if code := stranger.closed(); code != relay.CloseUnauthorized {
		t.Errorf("not registered: %v", code)
	}

	lost := h.browserOf(cookie)
	waiting, release := h.hub.Stall()
	h.hub.DeviceRevoked(paired["deviceId"].(string))
	try(lost)
	if !waiting(1 + len(commands)) {
		t.Fatal("the commands do not wait")
	}
	release()
	if code := lost.closed(); code != relay.CloseUnauthorized {
		t.Errorf("revoked: %v", code)
	}

	try(daemon)
	for _, cmd := range commands {
		daemonNotSent(t, daemon, cmd["type"].(string))
	}
	browser.notSent("event")

	for _, cmd := range commands {
		browser.send(cmd)
		daemon.next(cmd["type"].(string))
	}
}

// An answer relayed is in the operations log: whose subtask, its folder and what the person said.
func TestAnAnswerToATrustRequestIsInTheOperationsLog(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.trusting()
	var want []string
	for i, c := range []struct {
		more    map[string]any
		summary string
	}{
		{nil, "指示 → 画面の直し /repos/Gasho.GPUI [trust] (by "},
		{map[string]any{"trustRequest": "t2", "trust": false}, "指示 → 調べもの /repos/Gasho.Daemon [not trusted] (by "},
		{map[string]any{"trustRequest": "t0"}, "指示 [trust] (by "},
	} {
		browser.send(trustFolder(fmt.Sprint(i), machine, c.more))
		daemon.next("session.trustFolder")
		e := browser.next("event")["event"].(map[string]any)
		if e["event"] != "Gasho:session.trustFolder" || e["machine"] != machine || e["sessionId"] != "s1" || !strings.HasPrefix(e["summary"].(string), c.summary) {
			t.Errorf("told: %v", e)
		}
		want = append(want, asJSON(e))
	}
	var kept []string
	for _, e := range h.browserOfSnapshot(cookie)["operations"].([]any) {
		kept = append(kept, asJSON(e))
	}
	if strings.Join(kept, "\n") != strings.Join(want, "\n") {
		t.Errorf("kept: %v, not %v", kept, want)
	}
}

// A gasho-daemon that takes long to start a subtask is not said to have failed; an answer not to trust, which starts
// nothing, is told as the other operations are.
func TestASubtaskNotStartedInTimeIsNotSaidToHaveFailed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.trusting()
	for i, c := range []struct {
		trust bool
		why   string
	}{
		{true, "ubuntu からまだ応答がありません。起動が終わると、任せた作業のセッションが一覧に出ます。"},
		{false, "working server から応答がありません。"},
	} {
		rid := fmt.Sprint(i)
		browser.send(trustFolder(rid, machine, map[string]any{"trust": c.trust}))
		daemon.next("session.trustFolder")
		h.hub.CommandsTimeUp()
		if e := refusal(t, browser, rid); e != c.why {
			t.Errorf("%v: %v", c.trust, e)
		}
	}
}

// A gasho-daemon is told what the apps connected take right as it connects, after its welcome: each that any of them
// said, once, of those the protocol names. With none, it is told so.
func TestAGashoDaemonThatConnectsIsToldWhatTheAppsTake(t *testing.T) {
	h := start(t)
	_, _, browser, cookie := h.registered("1.180.0")
	told := func() string {
		t.Helper()
		_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
		daemon, err := h.dial("/ws/daemon", nil)
		if err != nil {
			t.Fatal(err)
		}
		daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.180.0"})
		if first := daemon.next(""); first["type"] != "welcome" {
			t.Fatalf("before the welcome: %v", first)
		}
		got := daemon.next("app.features", "plugins")
		daemonNotSent(t, daemon, "app.features")
		return asJSON(got)
	}
	if got := told(); got != `{"features":[],"type":"app.features"}` {
		t.Errorf("no app said any: %s", got)
	}
	browser.says("session.trustFolder", "later", "session.trustFolder", 1, nil)
	if got := told(); got != `{"features":["session.trustFolder"],"type":"app.features"}` {
		t.Errorf("one app: %s", got)
	}
	h.browserOf(cookie).says("machine.sessions")
	if got := told(); got != `{"features":["machine.sessions","session.trustFolder"],"type":"app.features"}` {
		t.Errorf("two apps: %s", got)
	}
}

// The gasho-daemons are told again as the first app that takes session.trustFolder says so and as the last one leaves,
// and of nothing in between.
func TestTheGashoDaemonsAreToldOnceWhatTheAppsTakeChanges(t *testing.T) {
	h := start(t)
	_, first, older, cookie := h.registered("1.180.0")
	second, _ := h.connecting("mac")
	daemons := []*peer{first, second}
	told := func(when, want string) {
		t.Helper()
		for i, d := range daemons {
			if got := asJSON(d.next("app.features")["features"]); got != want {
				t.Errorf("%s: the gasho-daemon %d is told %s, not %s", when, i, got, want)
			}
		}
	}
	nothing := func(when string) {
		t.Helper()
		t.Log(when)
		for _, d := range daemons {
			daemonNotSent(t, d, "app.features")
		}
	}
	const none, both, one = `[]`, `["machine.sessions","session.trustFolder"]`, `["machine.sessions"]`

	older.says("machine.sessions")
	told("an app that does not take it", one)
	a, b := h.browserOf(cookie), h.browserOf(cookie)
	nothing("apps that said nothing yet")
	a.says("machine.sessions", "session.trustFolder")
	told("the first app", both)
	b.says("session.trustFolder", "machine.sessions")
	a.says("machine.sessions", "session.trustFolder")
	nothing("the second app, and the first again")
	h.leaves(a)
	nothing("the first app left")
	h.leaves(b)
	told("the last app left", one)

	// One that says it no longer, and one whose registration is revoked, take it no more either.
	older.says("session.trustFolder")
	told("another takes it", `["session.trustFolder"]`)
	older.says()
	told("it says it no longer", none)
	_, headers, paired := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "browser", "name": "lost"}, nil)
	h.browserOf(strings.Split(headers.Get("Set-Cookie"), ";")[0]).says("session.trustFolder")
	told("one more takes it", `["session.trustFolder"]`)
	h.hub.DeviceRevoked(paired["deviceId"].(string))
	told("its registration is revoked", none)
	nothing("its connection is closed")
}

// A gasho-daemon of before passes by app.features and never says trustRequests: an answer, which it would not answer,
// is refused at once, and its connection and the other operations go on as they did.
func TestAGashoDaemonOfBeforeTrustRequestsGoesOnAsItDid(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.179.0")
	browser.says("machine.sessions", "session.trustFolder")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "title": "指示"}}})
	browser.next("machine.sessions")
	browser.send(trustFolder("a", machine, nil))
	if e := refusal(t, browser, "a"); e != "このセッションに、フォルダーを信頼するかの確認はありません。" {
		t.Errorf("refused: %v", e)
	}
	daemonNotSent(t, daemon, "session.trustFolder")
	browser.send(map[string]any{"type": "session.input", "requestId": "b", "machine": machine, "sessionId": "s1", "text": "続けて"})
	got := daemon.next("session.input")
	daemon.send(map[string]any{"type": "command.result", "requestId": got["requestId"], "result": map[string]any{"ok": true}})
	if r := browser.next("command.result"); r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != true {
		t.Errorf("another operation: %v", r)
	}
}
