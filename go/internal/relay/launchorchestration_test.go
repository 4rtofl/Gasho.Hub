// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"testing"
)

// allAgents are the agents of a working server that can launch every one of them.
func allAgents() map[string]any {
	agents := map[string]any{}
	for _, agent := range []string{"claude", "codex", "antigravity", "qwen"} {
		agents[agent] = map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "effort"}}
	}
	return agents
}

// refusal is the error of the browser's next command.result, which is to answer requestID.
func refusal(t *testing.T, browser *peer, requestID string) any {
	t.Helper()
	r := browser.next("command.result")
	if r["requestId"] != requestID || r["result"].(map[string]any)["ok"] != false {
		t.Fatalf("%s is not refused: %v", requestID, r)
	}
	return r["result"].(map[string]any)["error"]
}

// What a gasho-daemon says of a session.launch's orchestration and of the other agents' models (4rtofl/Gasho.Epic#1735)
// is told to the screens in its machine, a boolean only.
func TestCanLaunchOrchestrationAndCanLaunchAgentModelAreTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.120.0")
	keys := []string{"canLaunchOrchestration", "canLaunchAgentModel"}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchOrchestration": true, "canLaunchAgentModel": true})
	m := browser.next("machine")["machine"].(map[string]any)
	for _, key := range keys {
		if m[key] != true {
			t.Errorf("%s: %v", key, m[key])
		}
	}
	for _, wrong := range []any{"yes", 1, map[string]any{}, nil} {
		daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchOrchestration": wrong, "canLaunchAgentModel": wrong})
		m := browser.next("machine")["machine"].(map[string]any)
		for _, key := range keys {
			if v, has := m[key]; has {
				t.Errorf("%s said as %#v: %v", key, wrong, v)
			}
		}
	}
}

// A session.launch's orchestration is relayed as it is to a gasho-daemon that says canLaunchOrchestration.
func TestTheOrchestrationOfALaunchIsRelayed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchOrchestration": true, "agents": allAgents()})
	browser.next("machine")

	for _, agent := range []string{"claude", "codex", "antigravity", "qwen"} {
		for _, on := range []bool{true, false} {
			browser.send(map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg", "agent": agent, "orchestration": on})
			if launch := daemon.next("session.launch"); launch["orchestration"] != on || launch["agent"] != agent || launch["cwd"] != "/home/rg" {
				t.Fatalf("%s with %v: %v", agent, on, launch)
			}
		}
	}
}

// An orchestration that is not a boolean is refused, and so is one for a gasho-daemon that does not say
// canLaunchOrchestration, which would drop the launch without an answer. Neither reaches gasho-daemon.
func TestAnOrchestrationThatCannotBeTakenIsRefused(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	launch := func(requestID string, orchestration any) {
		browser.send(map[string]any{"type": "session.launch", "requestId": requestID, "machine": machine, "cwd": "/refused", "orchestration": orchestration})
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchOrchestration": true})
	browser.next("machine")
	for _, wrong := range []any{"yes", 1, nil, []any{true}} {
		launch("a", wrong)
		if e := refusal(t, browser, "a"); e != "オーケストレーションの指定が正しくありません。" {
			t.Errorf("%#v: %v", wrong, e)
		}
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true})
	browser.next("machine")
	for _, on := range []bool{true, false} {
		launch("b", on)
		if e := refusal(t, browser, "b"); e != "この working server の gasho-daemon は古いため、オーケストレーションを指定してセッションを起動できません。gasho-daemon を更新してください。" {
			t.Errorf("%v on an older gasho-daemon: %v", on, e)
		}
	}

	// The first launch gasho-daemon hears of is the one after them.
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg"})
	if got := daemon.next("session.launch"); got["cwd"] != "/home/rg" {
		t.Fatalf("a refused launch is relayed: %v", got)
	}
}

// agentModels are models of the other agents' lists, in the forms they are named: an agent's own, one of an API
// connection (provider/model), one with its variant, and Qwen Code's with its auth type.
var agentModels = []struct{ agent, model string }{
	{"codex", "gpt-5.6-luna"},
	{"codex", "openai/gpt-5.6-luna"},
	{"codex", "anthropic/claude-opus-5.6:beta"},
	{"antigravity", "gemini-pro-orchestrator"},
	{"antigravity", "gemini-4-neon"},
	{"qwen", "qwen3-coder(openai)"},
	{"qwen", "Qwen/Qwen3-Coder-480B@fp8(openai)"},
}

// A model of another agent's list is relayed as it is to a gasho-daemon that says canLaunchAgentModel, which knows
// whether the agent has it.
func TestALaunchWithAModelOfAnotherAgentIsRelayed(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canLaunchAgentModel": true, "agents": allAgents()})
	browser.next("machine")

	for _, x := range agentModels {
		browser.send(map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg", "agent": x.agent, "model": x.model})
		if launch := daemon.next("session.launch"); launch["model"] != x.model || launch["agent"] != x.agent || launch["cwd"] != "/home/rg" {
			t.Fatalf("%s with %s: %v", x.agent, x.model, launch)
		}
	}

	// One that cannot be a model's id is refused here.
	for _, wrong := range []any{"", "-m", "gpt 5", "gpt\n", 5, nil} {
		browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/refused", "agent": "codex", "model": wrong})
		if e := refusal(t, browser, "b"); e != "モデルの指定が正しくありません。" {
			t.Errorf("%#v: %v", wrong, e)
		}
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg", "agent": "codex"})
	if got := daemon.next("session.launch"); got["cwd"] != "/home/rg" || got["model"] != nil {
		t.Fatalf("after the refused ones: %v", got)
	}
}

// A model of another agent's list is not relayed to a gasho-daemon that does not say canLaunchAgentModel. That the
// working server does not have the agent at all is said first.
func TestALaunchWithAModelOfAnotherAgentIsRefusedOnAnOlderGashoDaemon(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.120.0")
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": allAgents()})
	browser.next("machine")

	names := map[string]string{"codex": "Codex", "antigravity": "Antigravity", "qwen": "Qwen Code"}
	for _, x := range agentModels {
		browser.send(map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/refused", "agent": x.agent, "model": x.model})
		if e := refusal(t, browser, "a"); e != "この working server の gasho-daemon は古いため、"+names[x.agent]+" のモデルを指定してセッションを起動できません。gasho-daemon を更新してください。" {
			t.Errorf("%s with %s: %v", x.agent, x.model, e)
		}
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "b", "machine": machine, "cwd": "/home/rg", "agent": "codex"})
	if got := daemon.next("session.launch"); got["cwd"] != "/home/rg" {
		t.Fatalf("a refused launch is relayed: %v", got)
	}

	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "agents": map[string]any{}})
	browser.next("machine")
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/refused", "agent": "codex", "model": "gpt-5.6-luna"})
	if e := refusal(t, browser, "c"); e != "この working server では Codex を使えません。Codex を入れて、gasho-daemon を更新してください。" {
		t.Errorf("without Codex: %v", e)
	}
}

// What the screens sent before stays as it was, whatever gasho-daemon says of the new fields: a launch without
// orchestration is given none, Claude Code takes its aliases and the models of its own list only, and another agent an
// alias.
func TestALaunchAsBeforeIsUnchanged(t *testing.T) {
	for _, can := range []bool{false, true} {
		h := start(t)
		machine, daemon, browser, _ := h.registered("1.120.0")
		says := func(more map[string]any) {
			t.Helper()
			said := map[string]any{"type": "capabilities", "canLaunch": true, "agents": allAgents()}
			if can {
				said["canLaunchOrchestration"], said["canLaunchAgentModel"] = true, true
			}
			for k, v := range more {
				said[k] = v
			}
			daemon.send(said)
			browser.next("machine")
		}
		launch := func(requestID, cwd string, more map[string]any) {
			cmd := map[string]any{"type": "session.launch", "requestId": requestID, "machine": machine, "cwd": cwd}
			for k, v := range more {
				cmd[k] = v
			}
			browser.send(cmd)
		}
		relayed := func(model any) {
			t.Helper()
			got := daemon.next("session.launch")
			if _, has := got["orchestration"]; has || got["model"] != model || got["cwd"] != "/home/rg" {
				t.Fatalf("can %v: %v", can, got)
			}
		}
		says(nil)

		launch("a", "/home/rg", nil)
		relayed(nil)
		launch("b", "/home/rg", map[string]any{"model": "opus"})
		relayed("opus")
		launch("c", "/home/rg", map[string]any{"agent": "codex", "model": "opus"})
		relayed("opus")

		// canLaunchAgentModel says nothing of Claude Code's models.
		launch("d", "/refused", map[string]any{"model": "claude-mythos-5-2"})
		if e := refusal(t, browser, "d"); e != "この working server の gasho-daemon は古いため、Claude Code の一覧のモデルを扱えません。gasho-daemon を更新してください。" {
			t.Errorf("can %v: a model of Claude Code's list: %v", can, e)
		}
		for _, agent := range []any{nil, "claude"} {
			more := map[string]any{"model": "anthropic/claude-opus-5.6"}
			if agent != nil {
				more["agent"] = agent
			}
			launch("e", "/refused", more)
			if e := refusal(t, browser, "e"); e != "モデルの指定が正しくありません。" {
				t.Errorf("can %v: a model Claude Code does not name: %v", can, e)
			}
		}
		says(map[string]any{"modelCatalog": []any{map[string]any{"value": "claude-mythos-5-2", "displayName": "Mythos 5.2"}}})
		launch("f", "/home/rg", map[string]any{"model": "claude-mythos-5-2"})
		relayed("claude-mythos-5-2")
	}
}
