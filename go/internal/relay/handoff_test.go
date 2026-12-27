// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"strings"
	"testing"
)

// The use of a plan from which a subtask is given to another model, and the session that gives the work asks to be
// handed over (4rtofl/Gasho.Epic#1737), is kept and told with the other settings of the orchestration.
func TestTheLimitsOfTheOrchestrationAreKeptAndTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, cookie := h.registered("1.122.0")
	set := func(rid string, settings any) map[string]any {
		t.Helper()
		browser.send(map[string]any{"type": "orchestration.set", "requestId": rid, "settings": settings})
		return resultOf(t, browser, rid)
	}
	last := ""
	for i, settings := range []map[string]any{
		{"commander": map[string]any{"agent": "codex"}, "limits": map[string]any{"worker": 80, "commander": 100}},
		{"limits": map[string]any{"worker": 1}},
		{"limits": map[string]any{}},
		{"limits": map[string]any{"commander": 50}},
	} {
		last = asJSON(settings)
		if r := set(fmt.Sprint(i), settings); r["ok"] != true {
			t.Fatalf("%s: %v", last, r)
		}
		if got := asJSON(daemon.next("orchestration.settings")["settings"]); got != last {
			t.Fatalf("told to a gasho-daemon: %s, not %s", got, last)
		}
		if got := asJSON(orchestrationOf(h.browserOfSnapshot(cookie))); got != last {
			t.Fatalf("told to a screen: %s, not %s", got, last)
		}
	}

	phone := h.browserOf(cookie)
	const form, number = "残枠の閾値の指定が正しくありません。", "残枠の閾値は、1〜100 の整数にしてください。"
	for i, c := range []struct {
		limits any
		why    string
	}{
		{nil, form},
		{90, form},
		{[]any{90, 95}, form},
		{map[string]any{"worker": 0}, number},
		{map[string]any{"worker": 101}, number},
		{map[string]any{"worker": 90.5}, number},
		{map[string]any{"commander": "95"}, number},
		{map[string]any{"worker": 90, "commander": nil}, number},
		{map[string]any{"worker": 90, "soft": 80}, "オーケストレーションの設定に、この Gasho サーバーの知らない項目があります。gasho-hub を更新してください。"},
	} {
		if r := set(fmt.Sprint("wrong", i), map[string]any{"limits": c.limits}); r["ok"] != false || r["error"] != c.why {
			t.Errorf("%v: %v", c.limits, r)
		}
	}
	phone.notSent("server")
	h.restart()
	if got := asJSON(orchestrationOf(h.browserOfSnapshot(cookie))); got != last {
		t.Fatalf("kept: %s, not %s", got, last)
	}
	if _, told := h.connecting("mac"); asJSON(told) != last {
		t.Fatalf("told to a gasho-daemon that connects: %v", told)
	}
}

// The limits a gasho-daemon goes by without settings are told in its machine; those that are not as expected are left
// out alone.
func TestTheLimitsOfAGashoDaemonAreTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.122.0")
	for _, c := range []struct {
		limits any
		want   string
	}{
		{map[string]any{"worker": 90, "commander": 95}, `{"limits":{"commander":95,"worker":90},"models":[],"roles":[]}`},
		{map[string]any{"worker": 90, "commander": 95, "since": 1}, `{"limits":{"commander":95,"worker":90},"models":[],"roles":[]}`},
		{map[string]any{"worker": 90}, `{"models":[],"roles":[]}`},
		{map[string]any{"worker": 90, "commander": 101}, `{"models":[],"roles":[]}`},
		{nil, `{"models":[],"roles":[]}`},
	} {
		daemon.send(map[string]any{"type": "capabilities", "canLaunch": true,
			"orchestrationDefaults": map[string]any{"models": []any{}, "roles": []any{}, "limits": c.limits}})
		if got := asJSON(browser.next("machine")["machine"].(map[string]any)["orchestrationDefaults"]); got != c.want {
			t.Errorf("%v: %s", c.limits, got)
		}
	}
}

// limitReached is a limit with all it can say (OrchestrationLimit).
func limitReached() map[string]any {
	return map[string]any{"agent": "claude", "account": "u2", "window": map[string]any{"minutes": 300, "name": "Sonnet"},
		"kind": "reached", "percent": 99.5, "resetsAt": 1798200000000}
}

// changed is an object with fields changed; undefined ones (absent) taken away.
func changed(m map[string]any, more map[string]any) map[string]any {
	out := map[string]any{}
	for k, v := range m {
		out[k] = v
	}
	for k, v := range more {
		if v == absent {
			delete(out, k)
		} else {
			out[k] = v
		}
	}
	return out
}

const absent = "(absent)"

// Which models a subtask was not given to and why (rerouted), and what a session that gives the work asks once its
// plan runs out (handoff), are told to the screens with the session. What is not as expected of them is left out
// alone: the session stays.
func TestTheReroutesAndTheHandoffOfASessionAreTold(t *testing.T) {
	h := start(t)
	_, daemon, whole, cookie := h.registered("1.122.0")
	diffs := h.browserOf(cookie)
	diffs.send(map[string]any{"type": "features", "features": []any{"machine.sessions"}})
	diffs.notSent("machine.sessions")

	opus := map[string]any{"agent": "claude", "model": "opus"}
	astra := map[string]any{"agent": "codex", "account": "home", "model": "gpt-6.3-astra"}
	near := map[string]any{"agent": "codex", "window": map[string]any{}, "kind": "near"}
	handoff := map[string]any{"id": "h1", "limit": limitReached(), "candidates": []any{astra, opus}}
	type fields = map[string]any
	for i, c := range []struct{ told, want fields }{
		{fields{}, fields{}},
		{fields{"rerouted": []any{fields{"from": opus, "limit": limitReached()}, fields{"from": astra, "limit": near}}, "handoff": handoff},
			fields{"rerouted": []any{fields{"from": opus, "limit": limitReached()}, fields{"from": astra, "limit": near}}, "handoff": handoff}},
		// One of another agent, a model with no name or a kind it does not know: that reroute goes, the others stay.
		{fields{"rerouted": []any{
			fields{"from": fields{"agent": "gemini", "model": "x"}, "limit": near},
			fields{"from": fields{"agent": "claude"}, "limit": near},
			fields{"from": opus, "limit": changed(near, fields{"kind": "soon"})},
			fields{"from": opus, "limit": changed(near, fields{"window": absent})},
			fields{"from": opus, "limit": changed(near, fields{"agent": "gemini"})},
			fields{"from": opus, "limit": changed(near, fields{"account": 5})},
			fields{"from": opus}, "opus", nil,
			fields{"from": opus, "limit": near, "since": 1},
		}}, fields{"rerouted": []any{fields{"from": opus, "limit": near}}}},
		// What a limit may leave out goes alone.
		{fields{"rerouted": []any{fields{"from": opus, "limit": changed(limitReached(), fields{
			"window": fields{"minutes": 1.5, "name": strings.Repeat("a", 101), "since": 1}, "percent": -1, "resetsAt": "soon", "since": 1})}}},
			fields{"rerouted": []any{fields{"from": opus, "limit": fields{"agent": "claude", "account": "u2", "window": fields{}, "kind": "reached"}}}}},
		{fields{"rerouted": "opus"}, fields{}},
		{fields{"rerouted": []any{}}, fields{}},
		{fields{"rerouted": []any{"opus"}, "handoff": handoff}, fields{"handoff": handoff}},
		// A candidate it does not know goes; a handoff with none is one that can still be declined.
		{fields{"handoff": changed(handoff, fields{"since": 1, "candidates": []any{fields{"agent": "gemini", "model": "x"}, opus, nil}})},
			fields{"handoff": changed(handoff, fields{"candidates": []any{opus}})}},
		{fields{"handoff": changed(handoff, fields{"candidates": []any{}})}, fields{"handoff": changed(handoff, fields{"candidates": []any{}})}},
		{fields{"handoff": changed(handoff, fields{"id": ""})}, fields{}},
		{fields{"handoff": changed(handoff, fields{"id": strings.Repeat("h", 101)})}, fields{}},
		{fields{"handoff": changed(handoff, fields{"limit": absent})}, fields{}},
		{fields{"handoff": changed(handoff, fields{"candidates": absent})}, fields{}},
		{fields{"handoff": nil}, fields{}},
	} {
		session := fields{"sessionId": "s1", "cwd": "/x", "status": "idle", "managed": true, "title": fmt.Sprint("第", i, "回"), "unknown": fields{"kept": true}}
		daemon.send(map[string]any{"type": "sessions", "sessions": []any{changed(session, c.told)}})
		want := asJSON([]any{changed(session, c.want)})
		if got := asJSON(whole.next("machine")["machine"].(map[string]any)["sessions"]); got != want {
			t.Errorf("%d: the machine: %s\nnot %s", i, got, want)
		}
		if got := asJSON(diffs.next("machine.sessions")["sessions"]); got != want {
			t.Errorf("%d: the session that changed: %s\nnot %s", i, got, want)
		}
	}
}

// asking is a session that asks to be handed over, on a working server with one that does not.
func (h *hubT) asking() (machine string, daemon, browser *peer, cookie string) {
	h.t.Helper()
	machine, daemon, browser, cookie = h.registered("1.122.0")
	session := func(id string, more map[string]any) any {
		return changed(map[string]any{"sessionId": id, "cwd": "/x", "status": "idle", "managed": true, "title": "指示"}, more)
	}
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		session("s1", map[string]any{"handoff": map[string]any{"id": "h1", "limit": limitReached(), "candidates": []any{map[string]any{"agent": "codex", "model": "gpt-6.3-astra"}}}}),
		session("s2", nil),
		session("s3", map[string]any{"handoff": map[string]any{"id": "h3"}}),
	}})
	browser.next("machine")
	return machine, daemon, browser, cookie
}

// What the person answers a handoff reaches its gasho-daemon, and what gasho-daemon answers the screen that sent it,
// the id of the new session or why there is none.
func TestTheAnswerToAHandoffIsRelayedAndAnswered(t *testing.T) {
	h := start(t)
	machine, daemon, browser, cookie := h.asking()
	phone := h.browserOf(cookie)
	for i, c := range []struct {
		to      any
		summary string
		result  map[string]any
	}{
		{map[string]any{"agent": "codex", "model": "gpt-6.3-astra"}, "指示 → codex gpt-6.3-astra (by ", map[string]any{"ok": true, "sessionId": "s9"}},
		{map[string]any{"agent": "claude", "account": "api-1", "model": "提供元/モデル 5"}, "指示 → claude 提供元/モデル 5 [account: api-1] (by ", map[string]any{"ok": false, "error": "このモデルは、いま使えません。"}},
		{nil, "指示 [stay] (by ", map[string]any{"ok": true}},
	} {
		rid := fmt.Sprint(i)
		cmd := map[string]any{"type": "session.handoff", "requestId": rid, "machine": machine, "sessionId": "s1", "handoff": "h1"}
		if c.to != nil {
			cmd["to"] = c.to
		}
		browser.send(cmd)
		if e := browser.next("event")["event"].(map[string]any); e["event"] != "Gasho:session.handoff" || !strings.HasPrefix(e["summary"].(string), c.summary) {
			t.Errorf("the operations log: %v", e)
		}
		got := daemon.next("session.handoff")
		if got["sessionId"] != "s1" || got["handoff"] != "h1" || asJSON(got["to"]) != asJSON(c.to) || got["requestId"] == rid {
			t.Fatalf("relayed: %v", got)
		}
		if _, has := got["to"]; has != (c.to != nil) {
			t.Fatalf("relayed: %v", got)
		}
		daemon.send(map[string]any{"type": "command.result", "requestId": got["requestId"], "result": c.result})
		if r := browser.next("command.result"); r["requestId"] != rid || asJSON(r["result"]) != asJSON(c.result) {
			t.Fatalf("answered: %v", r)
		}
	}
	phone.notSent("command.result")
	if h.idle().LastUserInputAt == 0 {
		t.Fatal("answering a handoff does not count as a person")
	}
}

// An answer to a handoff no session asks is refused, and so is one that is not as expected: neither reaches
// gasho-daemon.
func TestAnAnswerToAHandoffThatIsNotAskedIsRefused(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.asking()
	const none, wrong, model = "このセッションに、引き継ぎの確認はありません。", "引き継ぎの確認の指定が正しくありません。", "モデルの指定が正しくありません。"
	opus := map[string]any{"agent": "claude", "model": "opus"}
	answer := func(rid string, more map[string]any) {
		browser.send(changed(map[string]any{"type": "session.handoff", "requestId": rid, "machine": machine, "sessionId": "s1", "handoff": "h1"}, more))
	}
	for i, c := range []struct {
		more map[string]any
		why  string
	}{
		{map[string]any{"sessionId": "s2"}, none},
		{map[string]any{"sessionId": "s2", "to": opus}, none},
		// What was not as expected of what gasho-daemon told is not on the screens, nor can it be answered.
		{map[string]any{"sessionId": "s3", "handoff": "h3"}, none},
		{map[string]any{"sessionId": "gone"}, none},
		{map[string]any{"sessionId": absent}, "セッションの指定が正しくありません。"},
		{map[string]any{"handoff": absent}, wrong},
		{map[string]any{"handoff": ""}, wrong},
		{map[string]any{"handoff": strings.Repeat("h", 101)}, wrong},
		{map[string]any{"to": nil}, "エージェントの指定が正しくありません。"},
		{map[string]any{"to": map[string]any{"agent": "claude"}}, model},
		{map[string]any{"to": map[string]any{"agent": "claude", "account": "", "model": "opus"}}, "アカウントの指定が正しくありません。"},
	} {
		rid := fmt.Sprint(i)
		answer(rid, c.more)
		if e := refusal(t, browser, rid); e != c.why {
			t.Errorf("%v: %v", c.more, e)
		}
	}
	// The first gasho-daemon hears of is the one after them. Whether it still asks that handoff is its to say.
	answer("last", map[string]any{"handoff": "h0"})
	if got := daemon.next("session.handoff"); got["handoff"] != "h0" {
		t.Fatalf("a refused answer is relayed: %v", got)
	}
}

// A handoff gasho-daemon has not answered in time may still go on: it is not said to have failed. What else is not
// answered in time, a handoff declined with it, is told as before, and so is why a handoff is not answered at all.
func TestAHandoffNotAnsweredInTimeIsNotSaidToHaveFailed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.asking()
	const silent = "working server から応答がありません。"
	send := func(rid, command string, more map[string]any) {
		t.Helper()
		browser.send(changed(map[string]any{"type": command, "requestId": rid, "machine": machine, "sessionId": "s1"}, more))
	}
	to := map[string]any{"handoff": "h1", "to": map[string]any{"agent": "codex", "model": "gpt-6.3-astra"}}
	for i, c := range []struct {
		command string
		more    map[string]any
		why     string
	}{
		{"session.handoff", to, "ubuntu からまだ応答がありません。引き継ぎが終わると、新しい司令塔がセッションの一覧に出ます。"},
		{"session.handoff", map[string]any{"handoff": "h1"}, silent},
		{"session.fork", nil, silent},
		{"session.rename", map[string]any{"name": "続き"}, silent},
		{"session.interrupt", nil, silent},
	} {
		rid := fmt.Sprint(i)
		send(rid, c.command, c.more)
		daemon.next(c.command)
		h.hub.CommandsTimeUp()
		if e := refusal(t, browser, rid); e != c.why {
			t.Errorf("%s %v: %v", c.command, c.more, e)
		}
	}
	send("cut", "session.handoff", to)
	daemon.next("session.handoff")
	daemon.c.CloseNow()
	if e := refusal(t, browser, "cut"); e != "working server との接続が切れました。" {
		t.Errorf("the connection is lost: %v", e)
	}
	send("offline", "session.handoff", to)
	if e := refusal(t, browser, "offline"); e != "この working server はオフラインです。" {
		t.Errorf("offline: %v", e)
	}
}
