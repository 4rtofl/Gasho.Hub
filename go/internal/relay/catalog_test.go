// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"strings"
	"testing"
)

// A session's model is one of Claude Code's aliases or a value its list of models has ("claude-mythos-5-2",
// 4rtofl/Gasho.Epic#1159): letters, digits, "-", "." and "_", a letter or a digit first, up to 100. Another is refused
// before it is relayed.
func TestASessionsModelIsAnAliasOrAValueOfClaudeCodesList(t *testing.T) {
	for _, m := range []string{"default", "opus", "fable", "sonnet", "haiku", "claude-mythos-5-2", "claude-opus-4-8", "Model_1.5", strings.Repeat("a", 100)} {
		if !isModel(m) {
			t.Errorf("%q is refused", m)
		}
		for _, cmd := range []map[string]any{
			{"type": "session.launch", "cwd": "/home/rg", "model": m},
			{"type": "session.input", "sessionId": "s", "text": "x", "model": m},
		} {
			if got := validateCommand(cmd); got != "" {
				t.Errorf("%s with %q: %s", cmd["type"], m, got)
			}
		}
	}
	for _, m := range []any{"", "claude mythos", "-x", ".x", "_x", "a/b", "opus[1m]", "モデル", "a\n", strings.Repeat("a", 101), 5, true, nil} {
		if isModel(m) {
			t.Errorf("%#v is taken", m)
		}
		for _, cmd := range []map[string]any{
			{"type": "session.launch", "cwd": "/home/rg", "model": m},
			{"type": "session.input", "sessionId": "s", "text": "x", "model": m},
		} {
			if got := validateCommand(cmd); got != "モデルの指定が正しくありません。" {
				t.Errorf("%s with %#v: %q", cmd["type"], m, got)
			}
		}
	}
	// The other agents take an alias, as before, and a model of their own lists (4rtofl/Gasho.Epic#1735), whose form is
	// that of AgentInfo.models: whatever the screens are told of can be asked for.
	for _, m := range []string{"opus", "gpt-5.6-luna", "gemini-pro-orchestrator", "openai/gpt-5.6-luna", "qwen3-coder(openai)", strings.Repeat("a", 100)} {
		for _, agent := range []string{"codex", "antigravity", "qwen"} {
			if got := validateCommand(map[string]any{"type": "session.launch", "cwd": "/home/rg", "agent": agent, "model": m}); got != "" {
				t.Errorf("%s with %q: %s", agent, m, got)
			}
		}
	}
	for _, m := range []any{"", "gpt 5", "-x", "/x", "モデル", "a\n", strings.Repeat("a", 101), 5, true, nil} {
		for _, agent := range []string{"codex", "antigravity", "qwen"} {
			if got := validateCommand(map[string]any{"type": "session.launch", "cwd": "/home/rg", "agent": agent, "model": m}); got != "モデルの指定が正しくありません。" {
				t.Errorf("%s with %#v: %q", agent, m, got)
			}
		}
	}
}

// A list of models (CatalogModel[]) is kept to what the protocol names, each model as expected: those that are not are
// left out, a value is kept once, and the list is cut at 50. Nothing in it is taken for a name or a family Gasho knows.
func TestAListOfModelsIsKeptToTheModelsAsExpected(t *testing.T) {
	got := asText(t, catalogOf(js(t, `[
		{"value":"default","resolvedModel":"claude-opus-5-5","displayName":"Default (recommended)","description":"Opus 5.5","effortLevels":["low","high","high","none"],"fast":true,"supportsAutoMode":true},
		{"value":"claude-mythos-5-2","resolvedModel":"claude-mythos-5-2","displayName":"Mythos 5.2","overflow":true,"effortLevels":["low","medium","high","xhigh","max"]},
		{"value":"zeta-future-9","displayName":"Zeta 9","overflow":false,"fast":false},
		{"value":"claude-mythos-5-2","displayName":"Again"},
		{"value":"bad value","displayName":"Bad"},
		{"value":"no-name"},
		{"value":"empty-name","displayName":""},
		{"value":"bad-resolved","resolvedModel":"a b","displayName":"Resolved"},
		{"value":"bad-efforts","displayName":"Efforts","effortLevels":"high"},
		"opus",
		null
	]`)))
	want := `[{"description":"Opus 5.5","displayName":"Default (recommended)","effortLevels":["low","high"],"fast":true,"resolvedModel":"claude-opus-5-5","value":"default"},` +
		`{"displayName":"Mythos 5.2","effortLevels":["low","medium","high","xhigh","max"],"overflow":true,"resolvedModel":"claude-mythos-5-2","value":"claude-mythos-5-2"},` +
		`{"displayName":"Zeta 9","value":"zeta-future-9"},` +
		`{"displayName":"Resolved","value":"bad-resolved"},` +
		`{"displayName":"Efforts","value":"bad-efforts"}]`
	if got != want {
		t.Fatalf("kept:\n%s\nwant:\n%s", got, want)
	}
	if got := asText(t, catalogOf(js(t, `{"value":"opus"}`))); got != "undefined" {
		t.Fatalf("not a list: %s", got)
	}
	if got := asText(t, catalogOf(js(t, `[]`))); got != "[]" {
		t.Fatalf("empty: %s", got)
	}
	long := []any{}
	for i := range 60 {
		long = append(long, map[string]any{"value": "m-" + strings.Repeat("x", i), "displayName": "M"})
	}
	if kept, _ := catalogOf(long).([]any); len(kept) != 50 {
		t.Fatalf("long: %d", len(kept))
	}
	desc := strings.Repeat("あ", 400)
	kept := catalogOf([]any{map[string]any{"value": "m", "displayName": strings.Repeat("名", 61)}, map[string]any{"value": "n", "displayName": "N", "description": desc}}).([]any)
	if len(kept) != 1 || jsLen(kept[0].(map[string]any)["description"].(string)) != 300 {
		t.Fatalf("lengths: %v", kept)
	}
	if !catalogHas(catalogOf(js(t, `[{"value":"zeta-future-9","displayName":"Zeta 9"}]`)), "zeta-future-9") || catalogHas(undefined, "opus") {
		t.Fatal("catalogHas")
	}
}

// asText is a value as JSON, undefined as "undefined".
func asText(t *testing.T, v any) string {
	t.Helper()
	if !defined(v) {
		return "undefined"
	}
	return string(encode(v))
}
