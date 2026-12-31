// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

// The tools of the prompt input for every agent: Plan, the goal, the orchestration and Codex's Fast
// (4rtofl/Gasho.Epic#2100, 4rtofl/Gasho.Hub#446, docs/agent-tools.md).

import (
	"reflect"
	"strings"
	"testing"
)

// agentTools are the fields of a session.input this adds, with their names for people.
var agentTools = []struct{ key, name string }{{"plan", "Plan"}, {"goal", "ゴール"}, {"orchestration", "オーケストレーション"}}

// toolsHub is a hub with a working server whose Claude Code (session c1) and Codex (x1) take every tool, and whose Qwen
// Code (q1) takes no orchestration; machine is what the screens were told of it.
func toolsHub(t *testing.T) (id string, daemon, browser *peer, machine map[string]any) {
	t.Helper()
	h := start(t)
	id, daemon, browser, _ = h.registered("1.140.0")
	agent := func(operations ...any) map[string]any {
		return map[string]any{"status": "available", "canLaunch": true, "operations": operations}
	}
	codex := agent("model", "effort", "fast", "plan", "goal", "orchestration")
	codex["models"] = []any{
		map[string]any{"id": "gpt-6-luna", "name": "GPT-6-Luna", "efforts": []any{"low"}, "fast": true},
		map[string]any{"id": "gpt-6-mini", "name": "GPT-6-Mini", "efforts": []any{}, "fast": false},
		map[string]any{"id": "gpt-5", "name": "GPT-5", "efforts": []any{}, "fast": "yes"},
		map[string]any{"id": "gpt-4", "name": "GPT-4", "efforts": []any{}},
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true,
		"features": []any{"model", "effort", "ultracode", "fast", "files", "plan", "goal", "orchestration", "later"},
		"agents": map[string]any{
			"claude": agent("model", "ultracode", "fast", "plan", "goal", "orchestration", "later"),
			"codex":  codex,
			"qwen":   agent("model", "plan", "goal"),
		}})
	browser.next("machine")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{
		map[string]any{"sessionId": "c1", "cwd": "/home/rg", "status": "idle", "managed": true, "plan": true, "orchestration": true},
		map[string]any{"sessionId": "x1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "codex"},
		map[string]any{"sessionId": "q1", "cwd": "/home/rg", "status": "idle", "managed": true, "agent": "qwen"},
	}})
	return id, daemon, browser, browser.next("machine")["machine"].(map[string]any)
}

// toolInput is an input to a session with more fields.
func toolInput(requestID, machine, session string, more map[string]any) map[string]any {
	cmd := map[string]any{"type": "session.input", "requestId": requestID, "machine": machine, "sessionId": session, "text": "直して"}
	for k, v := range more {
		cmd[k] = v
	}
	return cmd
}

// What a gasho-daemon says it and its agents can of them is told to the screens; what no Gasho knows is not.
func TestTheToolsOfAGashoDaemonAndItsAgentsAreTold(t *testing.T) {
	_, _, _, m := toolsHub(t)
	if got := asJSON(m["features"]); got != `["model","effort","ultracode","fast","files","plan","goal","orchestration"]` {
		t.Errorf("features: %s", got)
	}
	for agent, want := range map[string]string{
		"claude": `["model","ultracode","fast","plan","goal","orchestration"]`,
		"codex":  `["model","effort","fast","plan","goal","orchestration"]`,
		"qwen":   `["model","plan","goal"]`,
	} {
		if got := asJSON(m["agents"].(map[string]any)[agent].(map[string]any)["operations"]); got != want {
			t.Errorf("operations of %s: %s", agent, got)
		}
	}
}

// The models with Fast, and whether a session is in Plan and has the orchestration, reach the screens.
func TestTheFastOfAModelAndThePlanAndOrchestrationOfASessionAreTold(t *testing.T) {
	_, _, _, m := toolsHub(t)
	want := `[{"efforts":["low"],"fast":true,"id":"gpt-6-luna","name":"GPT-6-Luna"},` +
		`{"efforts":[],"id":"gpt-6-mini","name":"GPT-6-Mini"},{"efforts":[],"id":"gpt-5","name":"GPT-5"},{"efforts":[],"id":"gpt-4","name":"GPT-4"}]`
	if got := asJSON(m["agents"].(map[string]any)["codex"].(map[string]any)["models"]); got != want {
		t.Errorf("models: %s", got)
	}
	sessions := m["sessions"].([]any)
	if on := sessions[0].(map[string]any); on["plan"] != true || on["orchestration"] != true {
		t.Errorf("on: %v", on)
	}
	off := sessions[1].(map[string]any)
	for _, key := range []string{"plan", "orchestration"} {
		if v, has := off[key]; has {
			t.Errorf("%s of a session that does not say it: %v", key, v)
		}
	}
}

// Each of them, on or off, reaches gasho-daemon as it is and is written in the record's summary, after the others.
func TestAPlanAGoalAndAnOrchestrationAreRelayedAndRecorded(t *testing.T) {
	machine, daemon, browser, _ := toolsHub(t)
	sent := func(more map[string]any, tags string) {
		t.Helper()
		browser.send(toolInput("a", machine, "c1", more))
		if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して "+tags+" (by ") {
			t.Errorf("audit of %v: %v", more, e["summary"])
		}
		got := daemon.next("session.input")
		for k, v := range more {
			if got[k] != v {
				t.Errorf("%s: %v, not %v", k, got[k], v)
			}
		}
	}
	for _, tool := range agentTools {
		sent(map[string]any{tool.key: true}, "["+tool.key+": on]")
		sent(map[string]any{tool.key: false}, "["+tool.key+": off]")
	}
	sent(map[string]any{"fast": true, "plan": true, "goal": true, "orchestration": false}, "[fast: on] [plan: on] [goal: on] [orchestration: off]")
}

// One that is not a boolean is refused, and does not reach gasho-daemon.
func TestAPlanAGoalOrAnOrchestrationThatIsNotABooleanIsRefused(t *testing.T) {
	machine, daemon, browser, _ := toolsHub(t)
	for key, want := range map[string]string{
		"plan": "Plan の指定が正しくありません。", "goal": "ゴールの指定が正しくありません。", "orchestration": "オーケストレーションの指定が正しくありません。",
	} {
		for _, wrong := range []any{"on", 1, nil, []any{true}} {
			browser.send(toolInput("a", machine, "c1", map[string]any{key: wrong}))
			if e := refusal(t, browser, "a"); e != want {
				t.Errorf("%s as %#v: %v", key, wrong, e)
			}
		}
	}
	nothingRelayed(t, machine, daemon, browser)
}

// Those a gasho-daemon, or the session's agent, does not take are refused, on or off, with why.
func TestAToolTheGashoDaemonOrTheAgentCannotTakeIsRefused(t *testing.T) {
	machine, daemon, browser, _ := toolsHub(t)
	refused := func(session string, more map[string]any, want string) {
		t.Helper()
		browser.send(toolInput("a", machine, session, more))
		if e := refusal(t, browser, "a"); e != want {
			t.Errorf("%v to %s: %v", more, session, e)
		}
	}
	for _, on := range []bool{true, false} {
		refused("q1", map[string]any{"plan": true, "orchestration": on}, "このセッションのエージェントでは、オーケストレーションを使えません。")
	}

	// A gasho-daemon that can, whose Codex cannot.
	agents := map[string]any{"codex": map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model"}}}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": []any{"simplify", "plan", "goal", "orchestration"}, "agents": agents})
	browser.next("machine")
	for _, tool := range agentTools {
		refused("x1", map[string]any{tool.key: true}, "このセッションのエージェントでは、"+tool.name+"を使えません。")
	}
	refused("x1", map[string]any{"simplify": true, "plan": true, "goal": true}, "このセッションのエージェントでは、回答を簡略化、Plan、ゴールを使えません。")

	// An older gasho-daemon, whatever its agents are.
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": []any{"model", "fast"}, "agents": agents})
	browser.next("machine")
	const old = "この working server の gasho-daemon は古いため、次のものを扱えません："
	for _, tool := range agentTools {
		refused("c1", map[string]any{tool.key: true}, old+tool.name+"。gasho-daemon を更新してください。")
		refused("x1", map[string]any{tool.key: false}, old+tool.name+"。gasho-daemon を更新してください。")
	}
	refused("c1", map[string]any{"plan": true, "goal": true, "orchestration": true}, old+"Plan、ゴール、オーケストレーション。gasho-daemon を更新してください。")
	nothingRelayed(t, machine, daemon, browser)
}

// An input with fast to a session of Codex reaches gasho-daemon.
func TestTheFastOfACodexSessionIsRelayed(t *testing.T) {
	machine, daemon, browser, _ := toolsHub(t)
	for _, on := range []bool{true, false} {
		browser.send(toolInput("a", machine, "x1", map[string]any{"fast": on}))
		if got := daemon.next("session.input"); got["fast"] != on || got["sessionId"] != "x1" {
			t.Errorf("fast %v: %v", on, got)
		}
	}
}

// An input without them is relayed as before, with nothing added, by a gasho-daemon that takes them and by one of
// before.
func TestAnInputWithoutTheToolsIsRelayedAsBefore(t *testing.T) {
	machine, daemon, browser, _ := toolsHub(t)
	relayed := func() {
		t.Helper()
		for _, session := range []string{"c1", "x1", "q1"} {
			browser.send(toolInput("a", machine, session, map[string]any{"fast": true}))
			if e := browser.next("event")["event"].(map[string]any); !strings.HasPrefix(e["summary"].(string), "直して [fast: on] (by ") {
				t.Errorf("audit: %v", e["summary"])
			}
			got := daemon.next("session.input")
			delete(got, "requestId")
			if want := map[string]any{"type": "session.input", "sessionId": session, "text": "直して", "fast": true}; !reflect.DeepEqual(got, want) {
				t.Errorf("relayed: %v, not %v", got, want)
			}
		}
	}
	relayed()
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": []any{"model", "fast"}})
	if m := browser.next("machine")["machine"].(map[string]any); asJSON(m["features"]) != `["model","fast"]` {
		t.Errorf("features: %v", m["features"])
	}
	relayed()
}

// nothingRelayed is whether the inputs before this one stayed here: the first gasho-daemon hears of is this one.
func nothingRelayed(t *testing.T, machine string, daemon, browser *peer) {
	t.Helper()
	next := toolInput("next", machine, "c1", nil)
	next["text"] = "次"
	browser.send(next)
	if got := daemon.next("session.input"); got["text"] != "次" {
		t.Errorf("relayed though refused: %v", got)
	}
}
