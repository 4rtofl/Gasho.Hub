// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"
)

// js is a JSON value as the relay reads it.
func js(t *testing.T, text string) any {
	t.Helper()
	var v any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		t.Fatal(err)
	}
	return v
}

func TestJavaScriptChecks(t *testing.T) {
	for _, c := range []struct {
		v    any
		n    int64
		safe bool
	}{{3.0, 3, true}, {3.5, 0, false}, {"3", 0, false}, {9007199254740992.0, 0, false}} {
		if n, ok := safeInteger(c.v); n != c.n || ok != c.safe {
			t.Errorf("safeInteger(%v): %d %v", c.v, n, ok)
		}
	}
	if !truthy("x") || truthy(0.0) || !truthy(map[string]any{}) || truthy(undefined) || truthy(nil) || truthy("") {
		t.Error("truthy")
	}
	if jsLen("😀") != 2 || jsSlice("a😀b", 2) != "a" || jsSlice("a😀b", 3) != "a😀" {
		t.Error("UTF-16 units")
	}
	if !hasControl("a\nb") || hasControl("a b") || !hasControl("\u0085") {
		t.Error("hasControl")
	}
	if jsTrim("　 x \ufeff") != "x" || hasSpace("a\u0085b") {
		t.Error("white space")
	}
	for v, want := range map[any]string{1.0: "1", 1.5: "1.5", 1e21: "1e+21", nil: "null", "s": "s", true: "true"} {
		if got := jsString(v); got != want {
			t.Errorf("String(%v): %q", v, got)
		}
	}
	if jsString([]any{1.0, nil, "a"}) != "1,,a" || jsString(map[string]any{}) != "[object Object]" {
		t.Error("String of an array or an object")
	}
	if got := obj("a", 1, "b", undefined, "c", nil); len(got) != 2 || got["c"] != nil {
		t.Errorf("obj: %v", got)
	}
	if string(encode(map[string]any{"a": "<&>"})) != `{"a":"<&>"}` {
		t.Error("encode escapes HTML")
	}
}

// src/relay/check.rs: versions.
func TestVersions(t *testing.T) {
	if !versionAtLeast("0.11.2", 0, 11) || versionAtLeast("0.9.9", 0, 10) || versionAtLeast("", 0, 1) || !versionAtLeast("1", 0, 99) {
		t.Error("versionAtLeast")
	}
	if !versionAfter("0.21.2", [3]int64{0, 21, 1}) || versionAfter("0.21.1", [3]int64{0, 21, 1}) {
		t.Error("versionAfter")
	}
}

// src/relay/check.rs: commands.
func TestCommands(t *testing.T) {
	if got := validateCommand(js(t, `{"type":"nope"}`)); got != "不明な命令です。" {
		t.Error(got)
	}
	if got := validateCommand(js(t, `{"type":"session.input","sessionId":"","text":"x"}`)); got != "セッションの指定が正しくありません。" {
		t.Error(got)
	}
	if got := validateCommand(js(t, `{"type":"session.input","sessionId":"s","text":" /model opus"}`)); got != modelRefused {
		t.Error(got)
	}
	if got := validateCommand(js(t, `{"type":"session.input","sessionId":"s","text":"/effort ultracode on"}`)); got != "" {
		t.Error(got)
	}
	// Fast is switched by the tools button (4rtofl/Gasho.Epic#780): a boolean is passed, /fast is refused with or
	// without on|off, as gasho-daemon does, and a word that only starts with fast is not.
	for text, want := range map[string]string{
		`{"type":"session.input","sessionId":"s","text":"x","fast":true}`:  "",
		`{"type":"session.input","sessionId":"s","text":"x","fast":false}`: "",
		`{"type":"session.input","sessionId":"s","text":"x","fast":"on"}`:  "Fast の指定が正しくありません。",
		`{"type":"session.input","sessionId":"s","text":"x","fast":null}`:  "Fast の指定が正しくありません。",
		`{"type":"session.input","sessionId":"s","text":"/fast"}`:          fastRefused,
		`{"type":"session.input","sessionId":"s","text":" /fast on"}`:      fastRefused,
		`{"type":"session.input","sessionId":"s","text":"/FAST off"}`:      fastRefused,
		`{"type":"session.input","sessionId":"s","text":"/fast\nどうぞ"}`:     fastRefused,
		`{"type":"session.input","sessionId":"s","text":"/faster"}`:        "",
		`{"type":"session.input","sessionId":"s","text":"速く /fast on"}`:    "",
	} {
		if got := validateCommand(js(t, text)); got != want {
			t.Errorf("%s: %q", text, got)
		}
	}
	if got := validateCommand(js(t, `{"type":"session.input","sessionId":"s","text":" ! "}`)); got != "「!」のあとに、実行するコマンドを入れてください。" {
		t.Error(got)
	}
	if got := validateCommand(js(t, `{"type":"session.interrupt","sessionId":"s"}`)); got != "" {
		t.Error(got)
	}
	if got := validateCommand(js(t, `{"type":"session.cancelInput","sessionId":"s","inputId":"r1"}`)); got != "" {
		t.Error(got)
	}
	for _, wrong := range []string{`{"type":"session.cancelInput","sessionId":"s"}`, `{"type":"session.cancelInput","sessionId":"s","inputId":""}`, `{"type":"session.cancelInput","sessionId":"s","inputId":1}`} {
		if got := validateCommand(js(t, wrong)); got != "取り消す指示の指定が正しくありません。" {
			t.Error(wrong, got)
		}
	}
	for c, want := range map[string]string{
		`{"type":"repo.cloneable"}`:                          "",
		`{"type":"automation.set","id":"a1","enabled":true}`: "",
		`{"type":"automation.set","id":"","enabled":true}`:   "自動処理の指定が正しくありません。",
		`{"type":"automation.set","id":"a1"}`:                "止めるか再開するかの指定が正しくありません。",
		`{"type":"automation.runs"}`:                         "",
		`{"type":"automation.runs","id":"a1","limit":500}`:   "",
		`{"type":"automation.runs","limit":0}`:               "記録の数の指定が正しくありません。",
		`{"type":"automation.runs","limit":1.5}`:             "記録の数の指定が正しくありません。",
	} {
		if got := validateCommand(js(t, c)); got != want {
			t.Errorf("%s: %q", c, got)
		}
	}
	if got := validateCommand(js(t, `{"type":"session.pin","sessionId":"s","pinned":false}`)); got != "" {
		t.Error(got)
	}
	for wrong, want := range map[string]string{
		`{"type":"session.pin","pinned":true}`:                   "セッションの指定が正しくありません。",
		`{"type":"session.pin","sessionId":"s"}`:                 "固定の指定が正しくありません。",
		`{"type":"session.pin","sessionId":"s","pinned":"true"}`: "固定の指定が正しくありません。",
	} {
		if got := validateCommand(js(t, wrong)); got != want {
			t.Error(wrong, got)
		}
	}
	// The Reactions (4rtofl/Gasho.Epic#823): a name of 1 to 80, one emoji or none, the id as automation.set has it. An
	// edit takes emoji: null to take the emoji away; a new one is made without one by leaving it out.
	const wrongID, wrongName, wrongEmoji = "自動処理の指定が正しくありません。", "名前は 1〜80 文字で入れてください。", "絵文字の指定が正しくありません。"
	for c, want := range map[string]string{
		`{"type":"automation.create","name":"ci-fix"}`:                          "",
		`{"type":"automation.create","name":"ci-fix","emoji":"🔧"}`:              "",
		`{"type":"automation.create","name":"` + strings.Repeat("あ", 80) + `"}`: "",
		`{"type":"automation.create","name":"` + strings.Repeat("あ", 81) + `"}`: wrongName,
		`{"type":"automation.create"}`:                                          wrongName,
		`{"type":"automation.create","name":"  "}`:                              wrongName,
		`{"type":"automation.create","name":"a\nb"}`:                            wrongName,
		`{"type":"automation.create","name":1}`:                                 wrongName,
		`{"type":"automation.create","name":"ci-fix","emoji":""}`:               wrongEmoji,
		`{"type":"automation.create","name":"ci-fix","emoji":null}`:             wrongEmoji,
		`{"type":"automation.create","name":"ci-fix","emoji":"🔧🔨"}`:             wrongEmoji,
		`{"type":"automation.create","name":"ci-fix","emoji":"ci"}`:             wrongEmoji,
		`{"type":"automation.edit","id":"a1"}`:                                  "",
		`{"type":"automation.edit","id":"a1","name":"ci","emoji":"🛠️"}`:         "",
		`{"type":"automation.edit","id":"a1","emoji":null}`:                     "",
		`{"type":"automation.edit","id":"a1","emoji":""}`:                       wrongEmoji,
		`{"type":"automation.edit","id":"a1","emoji":7}`:                        wrongEmoji,
		`{"type":"automation.edit","id":"a1","name":""}`:                        wrongName,
		`{"type":"automation.edit","id":"a1","name":null}`:                      wrongName,
		`{"type":"automation.edit","name":"ci"}`:                                wrongID,
		`{"type":"automation.remove","id":"a1"}`:                                "",
		`{"type":"automation.remove"}`:                                          wrongID,
		`{"type":"automation.run","id":"a1"}`:                                   "",
		`{"type":"automation.run","id":"` + strings.Repeat("a", 101) + `"}`:     wrongID,
		`{"type":"automation.chat","id":"a1"}`:                                  "",
		`{"type":"automation.chat","id":""}`:                                    wrongID,
	} {
		if got := validateCommand(js(t, c)); got != want {
			t.Errorf("%s: %q", c, got)
		}
	}
}

// One emoji, as a Reaction has it (4rtofl/Gasho.Epic#823): with its variation selector, skin tone, ZWJ, keycap and tags;
// not two, not a letter or a word.
func TestEmoji(t *testing.T) {
	for _, e := range []string{
		"🔧", "❤️", "☺", "‼️", "™️", "⬆️", "👍🏽", "👨‍👩‍👧‍👦", "🏳️‍🌈", "🇯🇵", "1️⃣", "#⃣", "🏴󠁧󠁢󠁥󠁮󠁧󠁿", "©️", "㊗️", "🫠",
		strings.Repeat("👨‍", 10) + "👨",
	} {
		if !isEmoji(e) {
			t.Errorf("%q is one", e)
		}
	}
	for _, e := range []any{
		"", "a", "あ", "ci", "🔧🔧", "🇯", "🇯🇵🇯", "1", "1⃣⃣", "🔧 ", " 🔧", "\u200D🔧", "🔧\u200D", "🏽", "\uFE0F", "🔧\n", "\u200B", "\u2060", "\u2014",
		strings.Repeat("👨‍", 11) + "👨", nil, 1,
	} {
		if isEmoji(e) {
			t.Errorf("%q is not one", e)
		}
	}
}

// src/relay/check.rs: base64.
func TestBase64(t *testing.T) {
	if !isBase64("aGk=") || isBase64("a=b=") || base64Bytes("aGk=") != 2 {
		t.Error("base64")
	}
}

// apps/hub/test/hub.test.ts:1204 (4rtofl/Gasho.Legacy 3cbef57); src/relay/check.rs.
func TestValidateCommandChecksAnAnswerToAPermissionRequest(t *testing.T) {
	with := func(extra string) string {
		c := js(t, `{"type":"permission.answer","sessionId":"s1","permissionId":"p1","decision":"allow"}`).(map[string]any)
		for k, v := range js(t, extra).(map[string]any) {
			c[k] = v
		}
		return validateCommand(c)
	}
	for _, fine := range []string{
		`{}`, `{"decision":"always"}`,
		// Answers to Claude's questions, the mode an approved plan goes on in, and what to tell Claude on a denial.
		`{"answers":[{"picked":[1]},{"picked":[0,2],"text":"ほかにも"}]}`,
		`{"answers":[{"picked":[],"text":"どちらでもない"}]}`,
		`{"mode":"auto"}`, `{"mode":"default"}`,
		`{"decision":"deny","message":"ファイル名を変えて"}`,
	} {
		if got := with(fine); got != "" {
			t.Errorf("%s: %s", fine, got)
		}
	}
	for _, wrong := range []string{
		`{"permissionId":""}`, `{"decision":"maybe"}`, `{"answers":[]}`, `{"answers":[{"picked":[-1]}]}`,
		`{"answers":[{"picked":[1.5]}]}`, `{"answers":[{"picked":"1"}]}`, `{"answers":[{"picked":[],"text":3}]}`,
		`{"mode":"bypassPermissions"}`, `{"decision":"deny","message":"` + strings.Repeat("x", 20_001) + `"}`,
	} {
		if with(wrong) == "" {
			t.Errorf("%.80s: taken", wrong)
		}
	}
	if got := with(`{"answers":[{"picked":[],"text":"` + strings.Repeat("あ", 4001) + `"}]}`); !strings.Contains(got, "4000文字まで") {
		t.Error(got)
	}
}

func TestAnswerSummaryAndPosixJoin(t *testing.T) {
	r := js(t, `{"id":"p1","toolName":"AskUserQuestion","questions":[{"header":"色","options":[{"label":"赤"},{"label":"青"}]}]}`)
	cmd := js(t, `{"decision":"allow","answers":[{"picked":[1,5],"text":" ほか "}]}`)
	if got := answerSummary(cmd, r); got != "[answer] 色 → 青, ?, ほか" {
		t.Error(got)
	}
	if got := answerSummary(js(t, `{"decision":"deny","message":" 違う "}`), js(t, `{"toolName":"Bash","summary":"ls"}`)); got != "[deny] Bash ls — 違う" {
		t.Error(got)
	}
	if got := answerSummary(js(t, `{"decision":"allow"}`), undefined); got != "[allow]" {
		t.Error(got)
	}
	for _, c := range [][3]string{{"/a/b", "c", "/a/b/c"}, {"/a/b/", "../c", "/a/c"}, {"/", "x", "/x"}, {"", "", "."}, {"a", "b/", "a/b/"}} {
		if got := posixJoin(c[0], c[1]); got != c[2] {
			t.Errorf("posixJoin(%q, %q): %q", c[0], c[1], got)
		}
	}
}

func TestWhatWorkingServersTellIsKeptToWhatIsExpected(t *testing.T) {
	agents := agentsOf(js(t, `{"claude":{"status":"available","version":"2.1.0-beta.1","canLaunch":true,"operations":["model","x","model"]},"codex":{"status":"nope"},"antigravity":{"status":"loginRequired","version":"1.5.26","canLaunch":true,"operations":["effort","files","skills","ultracode","fast","chat","talk","chat"]},"gemini":{"status":"available"}}`))
	if got := string(encode(agents)); got != `{"antigravity":{"canLaunch":true,"operations":["effort","files","skills","ultracode","fast","chat"],"status":"loginRequired","version":"1.5.26"},"claude":{"canLaunch":true,"operations":["model"],"status":"available","version":"2.1.0-beta.1"}}` {
		t.Error(got)
	}
	if got := string(encode(agentModelsOf(js(t, `[{"id":"gpt-5.6-luna","name":"GPT-5.6-Luna","efforts":["low","x y"],"defaultEffort":"X"},{"id":"-a","name":"A","efforts":[]},{"id":"b","name":"","efforts":[]},{"id":"c","name":"C"}]`)))); got != `[{"efforts":["low"],"id":"gpt-5.6-luna","name":"GPT-5.6-Luna"}]` {
		t.Error(got)
	}
	update := updateInfoFor("0.30.0", js(t, `{"canUpdate":true,"installed":["0.29.0","x"],"progress":{"version":"0.31.0","step":"wait","at":5},"trialMs":0}`))
	if got := string(encode(update)); got != `{"canUpdate":true,"installed":["0.29.0"],"progress":{"at":5,"step":"wait","version":"0.31.0"}}` {
		t.Error(got)
	}
	if got := updateInfoFor("0.21.1", js(t, `{"canUpdate":true,"previous":"0.20.0"}`)).(map[string]any); got["canUpdate"] != false || got["command"] != daemonInstallCommand || defined(get(got, "previous")) {
		t.Error(got)
	}
	if defined(updateInfoOf(undefined)) || defined(agentsOf("x")) || defined(featuresOf(nil)) {
		t.Error("what is not an object is not kept")
	}
	days := tokenDaysOf(js(t, `[["2026-12-01",5],["2026-12-02",-1],["2026-1-03",3],["2026-12-04",2.5],["2026-12-05",0]]`))
	if len(days) != 2 || days[0] != (tokenDay{"2026-12-01", 5}) || days[1] != (tokenDay{"2026-12-05", 0}) {
		t.Error(days)
	}
	if !isPlanUsage(js(t, `{"at":1,"available":true,"fiveHour":{"percent":3},"models":[{"name":"Opus","percent":1,"resetsAt":2}]}`)) ||
		isPlanUsage(js(t, `{"at":1,"available":true,"models":[{"name":"","percent":1}]}`)) {
		t.Error("isPlanUsage")
	}
	if !isMemory(js(t, `{"total":2,"used":1}`)) || isMemory(js(t, `{"total":0,"used":0}`)) {
		t.Error("isMemory")
	}
}

// Qwen Code names a model with its auth type in parentheses (4rtofl/Gasho.Epic#837).
func TestAQwenCodeModelWithItsAuthTypeInParenthesesIsKept(t *testing.T) {
	got := string(encode(agentModelsOf(js(t, `[{"id":"qwen4-35b(openai)","name":"Qwen4","efforts":["none","low","high"],"defaultEffort":"high"}]`))))
	if got != `[{"defaultEffort":"high","efforts":["none","low","high"],"id":"qwen4-35b(openai)","name":"Qwen4"}]` {
		t.Error(got)
	}
	if isAgentModel("(openai)") {
		t.Error("an id starts with a letter or a digit")
	}
}

// 4rtofl/Gasho.Epic#1082: the worktrees worktree.check asks about are 1 to 100 absolute paths.
func TestTheWorktreesToCheckAreChecked(t *testing.T) {
	paths := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = fmt.Sprintf("/w/%d", i)
		}
		return out
	}
	for _, ok := range [][]any{paths(1), paths(100), {"/w/日本語 の名前", "/" + strings.Repeat("a", 1023)}} {
		if got := validateCommand(map[string]any{"type": "worktree.check", "paths": ok}); got != "" {
			t.Errorf("%v: %q", ok, got)
		}
	}
	for name, bad := range map[string]map[string]any{
		"no paths":         {},
		"null":             {"paths": nil},
		"not a list":       {"paths": "/w/a"},
		"0 paths":          {"paths": []any{}},
		"101 paths":        {"paths": paths(101)},
		"an empty path":    {"paths": []any{"/w/a", ""}},
		"a relative path":  {"paths": []any{"w/a", "/w/a"}},
		"~":                {"paths": []any{"~/w"}},
		"not a string":     {"paths": []any{"/w/a", float64(1)}},
		"a path too long":  {"paths": []any{"/" + strings.Repeat("a", 1024)}},
		"a path in a list": {"paths": []any{[]any{"/w/a"}}},
	} {
		bad["type"] = "worktree.check"
		if got := validateCommand(bad); got != "確かめる worktree の指定が正しくありません。" {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The Beta feature github-ref-cards (4rtofl/Gasho.Epic#1156, docs/github-ref-cards.md): github.refs reads 1 to 20
// Issues or PRs, each an owner and a repository by GitHub's letters for names and a number from 1. Any other is
// refused before it goes to gasho-daemon.
func TestTheIssuesAndPRsToReadAreChecked(t *testing.T) {
	const wrong = "Issue・PR の指定が正しくありません。"
	ref := func(owner, repo string, number any) map[string]any {
		return map[string]any{"owner": owner, "repo": repo, "number": number}
	}
	refs := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = ref("4rtofl", "Gasho.Epic", float64(i+1))
		}
		return out
	}
	ask := func(refs any) map[string]any {
		return map[string]any{"type": "github.refs", "refs": refs}
	}
	for _, ok := range []any{
		refs(1), refs(20),
		[]any{ref("4rtofl", "Gasho.Epic", float64(1156)), ref("octo-cat", "my_repo.js", float64(1)), ref("a", "-x", float64(2147483647))},
	} {
		if got := validateCommand(ask(ok)); got != "" {
			t.Errorf("%v: %q", ok, got)
		}
	}
	for name, bad := range map[string]map[string]any{
		"no refs":         {"type": "github.refs"},
		"not a list":      ask(ref("4rtofl", "Gasho.Epic", float64(1))),
		"0 refs":          ask([]any{}),
		"21 refs":         ask(refs(21)),
		"number 0":        ask([]any{ref("4rtofl", "Gasho.Epic", float64(0))}),
		"number -1":       ask([]any{ref("4rtofl", "Gasho.Epic", float64(-1))}),
		"number 1.5":      ask([]any{ref("4rtofl", "Gasho.Epic", 1.5)}),
		"number too big":  ask([]any{ref("4rtofl", "Gasho.Epic", float64(2147483648))}),
		"number a string": ask([]any{ref("4rtofl", "Gasho.Epic", "1")}),
		"no number":       ask([]any{map[string]any{"owner": "4rtofl", "repo": "Gasho.Epic"}}),
		"no owner":        ask([]any{map[string]any{"repo": "Gasho.Epic", "number": float64(1)}}),
		"empty owner":     ask([]any{ref("", "Gasho.Epic", float64(1))}),
		"owner -x":        ask([]any{ref("-x", "Gasho.Epic", float64(1))}),
		"owner a_b":       ask([]any{ref("a_b", "Gasho.Epic", float64(1))}),
		"owner a.b":       ask([]any{ref("a.b", "Gasho.Epic", float64(1))}),
		"owner of 40":     ask([]any{ref(strings.Repeat("a", 40), "Gasho.Epic", float64(1))}),
		"empty repo":      ask([]any{ref("4rtofl", "", float64(1))}),
		"repo .":          ask([]any{ref("4rtofl", ".", float64(1))}),
		"repo ..":         ask([]any{ref("4rtofl", "..", float64(1))}),
		"repo a/b":        ask([]any{ref("4rtofl", "a/b", float64(1))}),
		"repo a b":        ask([]any{ref("4rtofl", "a b", float64(1))}),
		"repo of 101":     ask([]any{ref("4rtofl", strings.Repeat("a", 101), float64(1))}),
		"not an object":   ask([]any{"4rtofl/Gasho.Epic#1"}),
	} {
		if got := validateCommand(bad); got != wrong {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// 4rtofl/Gasho.Epic#2117 / 4rtofl/Gasho.Hub#448 condition 2: github.refs.resolve checks sessionId, messageKey, text,
// 1..20 positive numbers, optional context turns, defaultRepo, and repos before relaying to gasho-daemon.
func TestTheGitHubRefResolutionRequestIsChecked(t *testing.T) {
	const wrong = "文脈推定の指定が正しくありません。"
	base := func() map[string]any {
		return map[string]any{
			"type":       "github.refs.resolve",
			"sessionId":  "s1",
			"messageKey": "m1",
			"text":       "#123 を確認した",
			"numbers":    []any{float64(123)},
		}
	}
	with := func(k string, v any) map[string]any {
		m := base()
		if v == nil {
			delete(m, k)
		} else {
			m[k] = v
		}
		return m
	}
	nums := func(n int) []any {
		out := make([]any, n)
		for i := range out {
			out[i] = float64(i + 1)
		}
		return out
	}
	repo := func(owner, name string) map[string]any {
		return map[string]any{"owner": owner, "repo": name}
	}
	full := base()
	full["numbers"] = nums(20)
	full["defaultRepo"] = repo("4rtofl", "Gasho.Epic")
	full["repos"] = []any{repo("4rtofl", "Gasho.GPUI"), repo("4rtofl", "Gasho.Hub")}
	full["context"] = []any{
		map[string]any{"role": "user", "text": "Gasho.GPUI の件"},
		map[string]any{"role": "assistant", "text": "確認します"},
	}
	for _, ok := range []map[string]any{base(), full} {
		if got := validateCommand(ok); got != "" {
			t.Errorf("%v: %q", ok, got)
		}
	}
	for name, bad := range map[string]map[string]any{
		"no sessionId":    with("sessionId", nil),
		"empty sessionId": with("sessionId", ""),
	} {
		if got := validateCommand(bad); got != "セッションの指定が正しくありません。" {
			t.Errorf("%s: %q", name, got)
		}
	}
	for name, bad := range map[string]map[string]any{
		"no messageKey":      with("messageKey", nil),
		"empty messageKey":   with("messageKey", ""),
		"no text":            with("text", nil),
		"text too long":      with("text", strings.Repeat("a", 16001)),
		"no numbers":         with("numbers", nil),
		"0 numbers":          with("numbers", []any{}),
		"21 numbers":         with("numbers", nums(21)),
		"number 0":           with("numbers", []any{float64(0)}),
		"number -1":          with("numbers", []any{float64(-1)}),
		"number 1.5":         with("numbers", []any{1.5}),
		"number too big":     with("numbers", []any{float64(2147483648)}),
		"number a string":    with("numbers", []any{"123"}),
		"bad defaultRepo":    with("defaultRepo", repo("-bad", "Gasho.Epic")),
		"bad repos item":     with("repos", []any{repo("4rtofl", "..")}),
		"too many repos":     with("repos", make([]any, 101)),
		"bad context role":   with("context", []any{map[string]any{"role": "system", "text": "x"}}),
		"bad context text":   with("context", []any{map[string]any{"role": "user", "text": float64(1)}}),
		"too many context":   with("context", make([]any, 11)),
		"context text large": with("context", []any{map[string]any{"role": "user", "text": strings.Repeat("a", 4001)}}),
	} {
		if got := validateCommand(bad); got != wrong {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// The permission setting a session is to have (4rtofl/Gasho.Epic#1842): an id as Codex names it, with codex-acp's
// profiles, of a session named.
func TestThePermissionSettingOfASessionIsChecked(t *testing.T) {
	ask := func(permission any) map[string]any {
		return map[string]any{"type": "session.setPermissions", "sessionId": "s1", "permission": permission}
	}
	for _, ok := range []string{
		"read-only", "ask", "workspace-write", "full-access-ask", "full-access", "permission-profile:team-dev_1.0",
		"permission-profile:org/team", "A", "0", strings.Repeat("x", 128),
	} {
		if got := validateCommand(ask(ok)); got != "" {
			t.Errorf("%q: %q", ok, got)
		}
	}
	for _, bad := range []any{
		undefined, nil, 1.0, true, []any{"ask"}, map[string]any{"id": "ask"},
		"", strings.Repeat("x", 129), "-ask", ":ask", ".ask", "/ask", "_ask", " ask", "ask ", "read only", "read\u3000only",
		"ask\n", "a\nb", "a\tb", "a\x00b", "a\x1bb", "a\x7fb", "a@b", "a+b", "a(b)", "a\\b", "a;b", "a\"b", "権限", "a権限",
	} {
		if got := validateCommand(ask(bad)); got != "権限の指定が正しくありません。" {
			t.Errorf("%#v: %q", bad, got)
		}
	}
	for _, sid := range []any{undefined, nil, "", 1.0, strings.Repeat("s", 101)} {
		cmd := ask("ask")
		cmd["sessionId"] = sid
		if got := validateCommand(cmd); got != "セッションの指定が正しくありません。" {
			t.Errorf("sessionId %#v: %q", sid, got)
		}
	}
	missing := ask("ask")
	delete(missing, "sessionId")
	if got := validateCommand(missing); got != "セッションの指定が正しくありません。" {
		t.Errorf("no sessionId: %q", got)
	}
}
