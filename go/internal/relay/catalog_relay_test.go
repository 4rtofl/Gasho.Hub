// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"strings"
	"testing"
)

// The models Claude Code offers (CatalogModel[], 4rtofl/Gasho.Epic#1159) reach the browsers: the working server's
// (MachineInfo.modelCatalog) and each account of Claude Code's (AgentAccount.modelCatalog), whatever their names. A
// model that is not one of the aliases ("claude-mythos-5-2") is relayed to a gasho-daemon that tells such a list, and
// refused for an older one, which does not take it; one not as expected is refused.
func TestAModelOfClaudeCodesListReachesTheWorkingServerAndOneNotAsExpectedIsRefused(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.108.0")
	result := func(requestID string) map[string]any {
		t.Helper()
		r := browser.next("command.result")
		if r["requestId"] != requestID {
			t.Fatalf("command.result: %v", r)
		}
		return r["result"].(map[string]any)
	}
	claude := map[string]any{"status": "available", "canLaunch": true, "operations": []any{"model", "effort", "ultracode", "fast"}}
	features := []any{"model", "effort", "ultracode", "fast", "files"}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "features": features, "agents": map[string]any{"claude": claude}})
	browser.next("machine")
	daemon.send(map[string]any{"type": "sessions", "sessions": []any{map[string]any{"sessionId": "s1", "cwd": "/home/rg", "status": "idle", "managed": true}}})
	browser.next("machine")

	// A gasho-daemon that tells no list takes the aliases only.
	tooOld := "この working server の gasho-daemon は古いため、Claude Code の一覧のモデルを扱えません。gasho-daemon を更新してください。"
	browser.send(map[string]any{"type": "session.launch", "requestId": "a", "machine": machine, "cwd": "/home/rg", "model": "claude-mythos-5-2"})
	if r := result("a"); r["error"] != tooOld {
		t.Fatalf("launch on an older gasho-daemon: %v", r)
	}
	browser.send(map[string]any{"type": "session.input", "requestId": "b", "machine": machine, "sessionId": "s1", "text": "x", "model": "claude-mythos-5-2"})
	if r := result("b"); r["error"] != tooOld {
		t.Fatalf("input on an older gasho-daemon: %v", r)
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg", "model": "opus"})
	if launch := daemon.next("session.launch"); launch["model"] != "opus" {
		t.Fatalf("an alias: %v", launch)
	}

	// The lists reach the browsers, kept to what is expected: an account of Codex, and an API connection, have none.
	catalog := []any{
		map[string]any{"value": "default", "resolvedModel": "claude-opus-5-5", "displayName": "Default (recommended)", "effortLevels": []any{"low", "high"}, "fast": true},
		map[string]any{"value": "claude-mythos-5-2", "resolvedModel": "claude-mythos-5-2", "displayName": "Mythos 5.2", "overflow": true, "supportsAutoMode": true},
		map[string]any{"value": "zeta-future-9", "displayName": "Zeta 9", "overflow": true},
		map[string]any{"value": "bad value", "displayName": "Bad"},
	}
	plain := []any{map[string]any{"value": "opus", "displayName": "Opus 5.5"}}
	accounts := map[string]any{
		"claude": map[string]any{"accounts": []any{
			map[string]any{"id": "home", "status": "available", "default": true, "modelCatalog": catalog},
			map[string]any{"id": "u2", "status": "available", "default": false, "modelCatalog": plain},
			map[string]any{"id": "local", "status": "available", "default": false, "api": map[string]any{"name": "手元", "model": "qwen3"}, "modelCatalog": plain},
		}},
		"codex": map[string]any{"accounts": []any{map[string]any{"id": "home", "status": "available", "default": true, "modelCatalog": plain}}},
	}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canPickAccount": true, "features": features,
		"agents": map[string]any{"claude": claude}, "modelCatalog": catalog, "accounts": accounts})
	m := browser.next("machine")["machine"].(map[string]any)
	kept := `[{"displayName":"Default (recommended)","effortLevels":["low","high"],"fast":true,"resolvedModel":"claude-opus-5-5","value":"default"},` +
		`{"displayName":"Mythos 5.2","overflow":true,"resolvedModel":"claude-mythos-5-2","value":"claude-mythos-5-2"},` +
		`{"displayName":"Zeta 9","overflow":true,"value":"zeta-future-9"}]`
	if got := asJSON(m["modelCatalog"]); got != kept {
		t.Fatalf("modelCatalog: %s", got)
	}
	if got := asJSON(m["accounts"]); got != `{"claude":{"accounts":[`+
		`{"default":true,"id":"home","modelCatalog":`+kept+`,"status":"available"},`+
		`{"default":false,"id":"u2","modelCatalog":[{"displayName":"Opus 5.5","value":"opus"}],"status":"available"},`+
		`{"api":{"model":"qwen3","name":"手元"},"default":false,"id":"local","status":"available"}]},`+
		`"codex":{"accounts":[{"default":true,"id":"home","status":"available"}]}}` {
		t.Fatalf("accounts: %s", got)
	}

	// Now a model of the list, and one Gasho does not know of, reach gasho-daemon as they were asked.
	browser.send(map[string]any{"type": "session.launch", "requestId": "d", "machine": machine, "cwd": "/home/rg", "model": "claude-mythos-5-2"})
	if e := browser.next("event")["event"].(map[string]any); !strings.Contains(e["summary"].(string), "[model: claude-mythos-5-2]") {
		t.Fatalf("audit: %v", e)
	}
	if launch := daemon.next("session.launch"); launch["model"] != "claude-mythos-5-2" {
		t.Fatalf("launch: %v", launch)
	}
	browser.send(map[string]any{"type": "session.input", "requestId": "e", "machine": machine, "sessionId": "s1", "text": "直して", "model": "zeta-future-9"})
	if input := daemon.next("session.input"); input["model"] != "zeta-future-9" || input["text"] != "直して" {
		t.Fatalf("input: %v", input)
	}
	// One not as expected is refused, and not relayed: the next launch gasho-daemon gets is the one after them.
	for id, model := range map[string]any{"f": "claude mythos", "g": "-x", "h": strings.Repeat("a", 101), "i": 5} {
		browser.send(map[string]any{"type": "session.launch", "requestId": id, "machine": machine, "cwd": "/home/rg", "model": model})
		if r := result(id); r["error"] != "モデルの指定が正しくありません。" {
			t.Fatalf("%v: %v", model, r)
		}
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "j", "machine": machine, "cwd": "/home/rg", "model": "sonnet"})
	if launch := daemon.next("session.launch"); launch["model"] != "sonnet" {
		t.Fatalf("after those refused: %v", launch)
	}
}

// The default model may be a model of Claude Code's list (defaultModel.set, 4rtofl/Gasho.Epic#1159). It is given to a
// launch, and told to a gasho-daemon (launch.defaults), only where the list it launches with has it: an older
// gasho-daemon does not take it, and an account without it could not run it. An alias is given as before.
func TestADefaultModelOfClaudeCodesListIsGivenOnlyWhereTheListHasIt(t *testing.T) {
	h := start(t)
	machine, daemon, browser, _ := h.registered("1.108.0")
	browser.send(map[string]any{"type": "defaultEffort.set", "requestId": "e0", "effort": "high"})
	browser.next("server.result")
	daemon.next("launch.defaults")
	catalog := []any{
		map[string]any{"value": "opus", "displayName": "Opus 5.5"},
		map[string]any{"value": "claude-mythos-5-2", "displayName": "Mythos 5.2", "overflow": true},
	}
	accounts := map[string]any{"claude": map[string]any{"accounts": []any{
		map[string]any{"id": "home", "status": "available", "default": true, "modelCatalog": catalog},
		map[string]any{"id": "u2", "status": "available", "default": false, "modelCatalog": []any{map[string]any{"value": "opus", "displayName": "Opus 5.5"}}},
	}}}
	daemon.send(map[string]any{"type": "capabilities", "canLaunch": true, "canPickAccount": true, "modelCatalog": catalog, "accounts": accounts})
	browser.next("machine")

	// A second working server whose gasho-daemon tells no list.
	_, _, mac := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": "mac"}, nil)
	other, _ := h.dial("/ws/daemon", nil)
	other.send(map[string]any{"type": "hello", "machineId": mac["deviceId"], "token": mac["token"], "daemonVersion": "1.24.0"})
	other.next("welcome")
	other.next("launch.defaults")
	other.send(map[string]any{"type": "capabilities", "canLaunch": true})
	browser.next("machine")

	browser.send(map[string]any{"type": "defaultModel.set", "requestId": "a", "model": "a b"})
	if r := browser.next("server.result"); r["result"].(map[string]any)["error"] != "モデルの指定が正しくありません。" {
		t.Fatalf("not as expected: %v", r)
	}
	browser.send(map[string]any{"type": "defaultModel.set", "requestId": "b", "model": "claude-mythos-5-2"})
	if s := browser.next("server")["server"].(map[string]any); s["defaultModel"] != "claude-mythos-5-2" {
		t.Fatalf("server: %v", s)
	}
	if r := browser.next("server.result"); r["requestId"] != "b" || r["result"].(map[string]any)["ok"] != true {
		t.Fatalf("server.result: %v", r)
	}
	if d := daemon.next("launch.defaults"); d["model"] != "claude-mythos-5-2" || d["effort"] != "high" {
		t.Fatalf("launch.defaults: %v", d)
	}
	if d := other.next("launch.defaults"); asJSON(d) != `{"effort":"high","type":"launch.defaults"}` {
		t.Fatalf("launch.defaults of an older gasho-daemon: %v", d)
	}

	// A launch with the default account gets it; one with an account whose list lacks it, and one on the older
	// gasho-daemon, get no model.
	browser.send(map[string]any{"type": "session.launch", "requestId": "c", "machine": machine, "cwd": "/home/rg"})
	if launch := daemon.next("session.launch"); launch["model"] != "claude-mythos-5-2" {
		t.Fatalf("launch: %v", launch)
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "d", "machine": machine, "cwd": "/home/rg", "account": "u2"})
	if launch := daemon.next("session.launch"); launch["model"] != nil || launch["account"] != "u2" {
		t.Fatalf("launch with u2: %v", launch)
	}
	browser.send(map[string]any{"type": "session.launch", "requestId": "e", "machine": mac["deviceId"], "cwd": "/home/rg"})
	if launch := other.next("session.launch"); launch["model"] != nil {
		t.Fatalf("launch on the older gasho-daemon: %v", launch)
	}

	// A gasho-daemon that connects is told it once its capabilities say a list that has it, not before.
	again, _ := h.dial("/ws/daemon", nil)
	again.send(map[string]any{"type": "hello", "machineId": mac["deviceId"], "token": mac["token"], "daemonVersion": "1.109.0"})
	again.next("welcome")
	if d := again.next("launch.defaults"); asJSON(d) != `{"effort":"high","type":"launch.defaults"}` {
		t.Fatalf("launch.defaults as it connects: %v", d)
	}
	again.send(map[string]any{"type": "capabilities", "canLaunch": true, "modelCatalog": catalog})
	if d := again.next("launch.defaults"); d["model"] != "claude-mythos-5-2" || d["effort"] != "high" {
		t.Fatalf("launch.defaults once told: %v", d)
	}
}
