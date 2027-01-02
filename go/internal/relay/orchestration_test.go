// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"
)

// orchestrationOf is ServerInfo.orchestration of a snapshot or a server message (nil when it has none).
func orchestrationOf(m map[string]any) any {
	return m["server"].(map[string]any)["orchestration"]
}

// connecting registers a working server and connects it: the settings of the orchestration it is told as it connects
// (nil when it is told none).
func (h *hubT) connecting(name string) (daemon *peer, settings any) {
	h.t.Helper()
	_, _, m := h.post("/api/pair", map[string]any{"code": h.code(), "kind": "machine", "name": name}, nil)
	daemon, err := h.dial("/ws/daemon", nil)
	if err != nil {
		h.t.Fatal(err)
	}
	daemon.send(map[string]any{"type": "hello", "machineId": m["deviceId"], "token": m["token"], "daemonVersion": "1.121.0"})
	daemon.next("welcome")
	for {
		switch said := daemon.next(""); said["type"] {
		case "orchestration.settings":
			settings = said["settings"]
		case "plugins":
			// The last of what a gasho-daemon that connects is told.
			return daemon, settings
		}
	}
}

// orchestrated are settings with each of what they can hold: the models of an agent's own list, of Claude Code's (an
// alias, a model of its list), of Qwen Code's and of an API connection, whose models have names of any form.
func orchestrated() map[string]any {
	return map[string]any{
		"commander": map[string]any{"agent": "codex", "model": "gpt-6.3-astra"},
		"models": []any{
			map[string]any{"agent": "claude", "model": "opus", "tags": []any{"複雑なコード", "Rust"}, "note": "Rust のレビューはこれ"},
			map[string]any{"agent": "claude", "account": "api-1", "model": "提供元/モデル 5 (beta)", "tags": []any{}, "note": ""},
			map[string]any{"agent": "claude", "account": "api-2", "model": "提供元/モデル 5 (beta)", "tags": []any{"低価格"}, "note": ""},
		},
		"roles": []any{
			map[string]any{"name": "実装", "effort": "xhigh"},
			map[string]any{"name": "レビュー・検証", "candidates": []any{
				map[string]any{"agent": "antigravity", "model": "gemini-4-neon", "effort": "recommended"},
				map[string]any{"agent": "qwen", "model": "qwen3-coder(openai)", "effort": "none"},
				map[string]any{"agent": "claude", "model": "claude-mythos-5-2"},
			}},
			map[string]any{"name": "Rust の確かめ", "effort": "recommended", "candidates": []any{
				map[string]any{"agent": "claude", "account": "api-1", "model": "提供元/モデル 5 (beta)", "effort": "max"},
			}},
			map[string]any{"name": "軽量作業", "candidates": []any{}},
		},
	}
}

// While no one has changed the settings of the orchestration (4rtofl/Gasho.Epic#1736), the screens are told there are
// none ({}, by which they know a Gasho server that keeps them), and gasho-daemon nothing.
func TestWithoutSettingsOfTheOrchestrationTheScreensAreToldThereAreNone(t *testing.T) {
	h := start(t)
	_, _, _, cookie := h.registered("1.121.0")
	if got := orchestrationOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("told to a screen: %v", got)
	}
	if _, told := h.connecting("mac"); told != nil {
		t.Fatalf("told to a gasho-daemon: %v", told)
	}
}

// Settings a screen sets are told to every screen and to every gasho-daemon, as they are, before the screen that set
// them hears it was done.
func TestTheSettingsOfTheOrchestrationAreToldToEveryScreenAndGashoDaemon(t *testing.T) {
	h := start(t)
	_, daemon, pc, cookie := h.registered("1.121.0")
	mac, _ := h.connecting("mac")
	phone := h.browserOf(cookie)
	want := orchestrated()

	pc.send(map[string]any{"type": "orchestration.set", "requestId": "a", "settings": want})
	if m := pc.next("server", "server.result"); m["type"] != "server" || !reflect.DeepEqual(orchestrationOf(m), want) {
		t.Fatalf("the screen that set them: %v", m)
	}
	if r := resultOf(t, pc, "a"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}
	if got := orchestrationOf(phone.next("server")); !reflect.DeepEqual(got, want) {
		t.Fatalf("another screen: %v", got)
	}
	for _, d := range []*peer{daemon, mac} {
		if got := d.next("orchestration.settings")["settings"]; !reflect.DeepEqual(got, want) {
			t.Fatalf("a gasho-daemon: %v", got)
		}
	}

	// Others take their place whole.
	want = map[string]any{"commander": map[string]any{"agent": "claude", "account": "api-1"}}
	pc.send(map[string]any{"type": "orchestration.set", "requestId": "b", "settings": want})
	if got := orchestrationOf(phone.next("server")); !reflect.DeepEqual(got, want) {
		t.Fatalf("replaced: %v", got)
	}
	if got := daemon.next("orchestration.settings")["settings"]; !reflect.DeepEqual(got, want) {
		t.Fatalf("replaced, to a gasho-daemon: %v", got)
	}
}

// The settings are kept over a restart of the Gasho server, and told to a gasho-daemon that connects later.
func TestTheSettingsOfTheOrchestrationAreKept(t *testing.T) {
	h := start(t)
	_, _, browser, cookie := h.registered("1.121.0")
	want := orchestrated()
	browser.send(map[string]any{"type": "orchestration.set", "requestId": "a", "settings": want})
	if r := resultOf(t, browser, "a"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}
	if _, told := h.connecting("mac"); !reflect.DeepEqual(told, want) {
		t.Fatalf("a gasho-daemon that connects: %v", told)
	}

	h.restart()
	if got := orchestrationOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, want) {
		t.Fatalf("after a restart: %v", got)
	}
	if _, told := h.connecting("linux"); !reflect.DeepEqual(told, want) {
		t.Fatalf("a gasho-daemon that connects after a restart: %v", told)
	}
}

// {} takes the settings away: the screens and the gasho-daemons connected are told {}, and it is as if no one had set
// any, after a restart too.
func TestEmptySettingsOfTheOrchestrationGoBackToGashoDaemonsOwn(t *testing.T) {
	h := start(t)
	_, daemon, browser, cookie := h.registered("1.121.0")
	browser.send(map[string]any{"type": "orchestration.set", "requestId": "a", "settings": orchestrated()})
	resultOf(t, browser, "a")
	daemon.next("orchestration.settings")

	browser.send(map[string]any{"type": "orchestration.set", "requestId": "b", "settings": map[string]any{}})
	if got := orchestrationOf(browser.next("server")); !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("told to a screen: %v", got)
	}
	if r := resultOf(t, browser, "b"); r["ok"] != true {
		t.Fatalf("set: %v", r)
	}
	if got := daemon.next("orchestration.settings")["settings"]; !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("told to a gasho-daemon: %v", got)
	}

	h.restart()
	if got := orchestrationOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, map[string]any{}) {
		t.Fatalf("after a restart: %v", got)
	}
	if _, told := h.connecting("mac"); told != nil {
		t.Fatalf("a gasho-daemon that connects: %v", told)
	}
}

// times is n of what makes one from its place.
func times(n int, one func(i int) any) []any {
	out := make([]any, n)
	for i := range out {
		out[i] = one(i)
	}
	return out
}

// Settings that cannot be kept are refused whole, with why: nothing is kept, and no one is told of a change.
func TestSettingsOfTheOrchestrationThatCannotBeKeptChangeNothing(t *testing.T) {
	h := start(t)
	_, daemon, browser, cookie := h.registered("1.121.0")
	phone := h.browserOf(cookie)
	kept := orchestrated()
	browser.send(map[string]any{"type": "orchestration.set", "requestId": "kept", "settings": kept})
	resultOf(t, browser, "kept")
	phone.next("server")
	daemon.next("orchestration.settings")

	type m = map[string]any
	model := func(more m) m {
		out := m{"agent": "codex", "model": "gpt-6.3-astra", "tags": []any{}, "note": ""}
		for k, v := range more {
			out[k] = v
		}
		return out
	}
	models := func(more m) any { return m{"models": []any{model(more)}} }
	role := func(r m) any { return m{"roles": []any{r}} }
	candidate := func(c m) any { return role(m{"name": "実装", "candidates": []any{c}}) }
	const (
		unknown = "オーケストレーションの設定に、この Gasho サーバーの知らない項目があります。gasho-hub を更新してください。"
		agent   = "エージェントの指定が正しくありません。"
		account = "アカウントの指定が正しくありません。"
		modelID = "モデルの指定が正しくありません。"
		effort  = "Effort の指定が正しくありません。"
	)
	for i, c := range []struct {
		settings any
		why      string
	}{
		{nil, "オーケストレーションの設定の指定が正しくありません。"},
		{[]any{}, "オーケストレーションの設定の指定が正しくありません。"},
		{m{"models": m{}}, "モデルの特徴の指定が正しくありません。"},
		{m{"roles": nil}, "役割の指定が正しくありません。"},
		// What this Gasho server does not know is not dropped without a word.
		{m{"quota": 20}, unknown},
		{m{"commander": m{"agent": "claude", "effort": "high"}}, unknown},
		{models(m{"effort": "high"}), unknown},
		{role(m{"name": "実装", "tags": []any{}}), unknown},
		{candidate(m{"agent": "claude", "model": "opus", "note": ""}), unknown},

		{m{"commander": nil}, agent},
		{m{"commander": m{"agent": "gemini"}}, agent},
		{m{"commander": m{"model": "opus"}}, agent},
		{m{"commander": m{"agent": "claude", "account": ""}}, account},
		{m{"commander": m{"agent": "claude", "account": strings.Repeat("a", 101)}}, account},
		{m{"commander": m{"agent": "claude", "model": nil}}, modelID},
		{models(m{"agent": "gemini"}), agent},
		{candidate(m{"agent": "gemini", "model": "gemini-4-neon"}), agent},
		{candidate(m{"agent": "claude"}), modelID},

		{models(m{"model": "gpt 6"}), modelID},
		{models(m{"model": "-m"}), modelID},
		{models(m{"model": strings.Repeat("a", 101)}), modelID},
		// The names of any form are an API connection's only, and those are Claude Code's.
		{models(m{"agent": "claude", "model": "anthropic/claude-opus-5.6"}), modelID},
		{models(m{"account": "a", "model": "gpt 6"}), modelID},
		{models(m{"agent": "claude", "account": "api-1", "model": "opus\n"}), modelID},
		{models(m{"agent": "claude", "account": "api-1", "model": strings.Repeat("a", 201)}), modelID},

		{role(m{"name": "実装", "effort": "ultra"}), effort},
		{role(m{"name": "実装", "effort": nil}), effort},
		{candidate(m{"agent": "claude", "model": "opus", "effort": "minimal"}), effort},

		{m{"roles": []any{m{"name": "実装", "effort": "high"}, m{"name": "設計・調査"}, m{"name": "実装"}}}, "同じ名前の役割が 2 つあります：実装"},
		{role(m{"effort": "high"}), "役割の名前の指定が正しくありません。"},
		{role(m{"name": " "}), "役割の名前が空です。"},
		{role(m{"name": " 実装"}), "役割の名前の前後に空白は使えません。"},
		{role(m{"name": "実\n装"}), "役割の名前に改行や制御文字は使えません。"},
		{role(m{"name": strings.Repeat("役", 61)}), "役割の名前は60文字までです。"},
		{role(m{"name": "実装", "candidates": m{}}), "役割の候補の指定が正しくありません。"},

		{m{"models": []any{model(nil), model(m{"account": "a"}), model(m{"note": "二度め"})}}, "同じモデルの特徴が 2 つあります：gpt-6.3-astra"},
		{models(m{"tags": nil}), "特徴のタグの指定が正しくありません。"},
		{models(m{"tags": []any{1}}), "特徴のタグの指定が正しくありません。"},
		{models(m{"tags": []any{"速い", ""}}), "特徴のタグが空です。"},
		{models(m{"tags": []any{strings.Repeat("速", 31)}}), "特徴のタグは30文字までです。"},
		{models(m{"note": nil}), "特徴のメモの指定が正しくありません。"},
		{models(m{"note": "速い\n安い"}), "特徴のメモに改行や制御文字は使えません。"},
		{models(m{"note": strings.Repeat("速", 301)}), "特徴のメモは300文字までです。"},

		{models(m{"tags": times(11, func(i int) any { return fmt.Sprint(i) })}), "特徴のタグは、1 つのモデルに10個までです。"},
		{m{"models": times(201, func(i int) any { return model(m{"model": fmt.Sprintf("gpt-%d", i)}) })}, "モデルの特徴は200個までです。"},
		{m{"roles": times(31, func(i int) any { return m{"name": fmt.Sprint(i)} })}, "役割は30個までです。"},
		{role(m{"name": "実装", "candidates": times(31, func(int) any { return m{"agent": "claude", "model": "opus"} })}), "役割の候補は、1 つの役割に30個までです。"},
	} {
		rid := fmt.Sprint(i)
		browser.send(map[string]any{"type": "orchestration.set", "requestId": rid, "settings": c.settings})
		if r := resultOf(t, browser, rid); r["ok"] != false || r["error"] != c.why {
			t.Errorf("%v: %v", asJSON(c.settings)[:min(200, len(asJSON(c.settings)))], r)
		}
	}
	browser.send(map[string]any{"type": "orchestration.set", "requestId": "none"})
	if r := resultOf(t, browser, "none"); r["ok"] != false || r["error"] != "オーケストレーションの設定の指定が正しくありません。" {
		t.Errorf("without settings: %v", r)
	}
	phone.notSent("server")
	if got := orchestrationOf(h.browserOfSnapshot(cookie)); !reflect.DeepEqual(got, kept) {
		t.Fatalf("kept: %v", got)
	}

	// At the limits, they are kept.
	most := m{
		"models": times(200, func(i int) any {
			return m{"agent": "claude", "account": strings.Repeat("a", 100), "model": fmt.Sprintf("%0200d", i),
				"tags": times(10, func(int) any { return strings.Repeat("速", 30) }), "note": strings.Repeat("速", 300)}
		}),
		"roles": times(30, func(i int) any {
			return m{"name": fmt.Sprintf("%060d", i), "effort": "low", "candidates": times(30, func(i int) any {
				return m{"agent": "codex", "model": fmt.Sprintf("%0100d", i), "effort": "medium"}
			})}
		}),
	}
	browser.send(map[string]any{"type": "orchestration.set", "requestId": "most", "settings": most})
	if got := orchestrationOf(phone.next("server")); !reflect.DeepEqual(got, most) {
		t.Fatal("at the limits: told otherwise")
	}
	if r := resultOf(t, browser, "most"); r["ok"] != true {
		t.Fatalf("at the limits: %v", r)
	}
	// The first a gasho-daemon hears of since those kept: none of the refused ones reached it.
	if got := daemon.next("orchestration.settings")["settings"]; !reflect.DeepEqual(got, most) {
		t.Fatalf("a gasho-daemon is told refused settings: %.200s", asJSON(got))
	}
}

// What a gasho-daemon says it goes by without settings (capabilities' orchestrationDefaults) is told to the screens in
// its machine, by which they know one that takes the settings: without what is not as expected.
func TestTheOrchestrationDefaultsOfAGashoDaemonAreTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.121.0")
	told := func(defaults any) any {
		t.Helper()
		said := map[string]any{"type": "capabilities", "canLaunch": true}
		if defaults != nil {
			said["orchestrationDefaults"] = defaults
		}
		daemon.send(said)
		return browser.nextWithin(5*time.Second, "machine")["machine"].(map[string]any)["orchestrationDefaults"]
	}
	type m = map[string]any
	opus := m{"agent": "claude", "model": "opus", "tags": []any{"複雑なコード"}, "note": "長く続くコーディングに向く"}
	astra := m{"agent": "codex", "model": "gpt-6.3-astra", "tags": []any{}, "note": ""}
	defaults := m{
		"models": []any{opus, astra},
		"roles": []any{
			m{"name": "実装", "candidates": []any{m{"agent": "claude", "model": "opus"}, m{"agent": "codex", "model": "gpt-6.3-astra"}}},
			m{"name": "軽量作業", "candidates": []any{m{"agent": "claude", "model": "haiku"}}},
		},
	}
	if got := told(defaults); !reflect.DeepEqual(got, defaults) {
		t.Fatalf("told: %v", got)
	}

	// An entry that is not as expected (an agent this Gasho server does not know, say) is left out, and so is a field
	// it does not know; the others stay.
	got := told(m{
		"models": []any{
			m{"agent": "gemini", "model": "gemini-4-neon", "tags": []any{}, "note": ""},
			m{"agent": "claude", "model": "opus", "tags": []any{"複雑なコード"}, "note": "長く続くコーディングに向く", "price": 5},
			m{"agent": "claude", "model": "opus", "tags": []any{}, "note": "二度め"},
			m{"agent": "claude", "model": "son net", "tags": []any{}, "note": ""},
			m{"agent": "claude", "model": "haiku", "tags": []any{1}, "note": ""},
			m{"agent": "claude", "model": "haiku", "tags": []any{}},
			"haiku", nil, astra,
		},
		"roles": []any{
			m{"name": "実装", "since": 1, "candidates": []any{
				m{"agent": "gemini", "model": "gemini-4-neon"}, m{"agent": "claude", "model": "opus", "price": 5}, "haiku", m{"agent": "codex", "model": "gpt-6.3-astra"}}},
			m{"name": "実装", "candidates": []any{}},
			m{"name": "", "candidates": []any{}},
			m{"name": "設計・調査"},
			nil,
			m{"name": "軽量作業", "candidates": []any{m{"agent": "claude", "model": "haiku"}}},
		},
	})
	if !reflect.DeepEqual(got, defaults) {
		t.Fatalf("without what is not as expected: %v", got)
	}

	for _, wrong := range []any{nil, "yes", []any{}, m{}, m{"models": []any{}}, m{"roles": []any{}}, m{"models": m{}, "roles": []any{}}} {
		if got := told(wrong); got != nil {
			t.Errorf("%v: %v", wrong, got)
		}
	}
}

// The effort a gasho-daemon recommends for a role (4rtofl/Gasho.Epic#1736) is told with it: a level, never
// "recommended". One that is not as expected is left out alone, and so is its level for hard work.
func TestTheEffortAGashoDaemonRecommendsForARoleIsTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.121.0")
	type m = map[string]any
	candidates := []any{m{"agent": "claude", "model": "opus"}}
	told := func(recommended any) any {
		t.Helper()
		daemon.send(m{"type": "capabilities", "canLaunch": true, "orchestrationDefaults": m{"models": []any{}, "roles": []any{
			m{"name": "実装", "recommended": recommended, "candidates": candidates}, m{"name": "軽量作業", "candidates": candidates},
		}}})
		defaults, _ := browser.next("machine")["machine"].(m)["orchestrationDefaults"].(m)
		roles, _ := defaults["roles"].([]any)
		if len(roles) != 2 || !reflect.DeepEqual(roles[1], m{"name": "軽量作業", "candidates": candidates}) {
			t.Fatalf("%v: the roles: %v", recommended, roles)
		}
		role := roles[0].(m)
		if role["name"] != "実装" || !reflect.DeepEqual(role["candidates"], candidates) {
			t.Fatalf("%v: the role: %v", recommended, role)
		}
		if r, has := role["recommended"]; has {
			return r
		}
		return "none told"
	}
	for _, level := range []any{"none", "low", "medium", "high", "xhigh", "max"} {
		for _, want := range []m{{"effort": level}, {"effort": "low", "hard": level}} {
			if got := told(want); !reflect.DeepEqual(got, want) {
				t.Errorf("%v: %v", want, got)
			}
		}
	}
	for _, hard := range []any{"recommended", "ultra", 5, nil} {
		if got := told(m{"effort": "medium", "hard": hard, "since": 1}); !reflect.DeepEqual(got, m{"effort": "medium"}) {
			t.Errorf("hard %v: %v", hard, got)
		}
	}
	for _, wrong := range []any{nil, "medium", []any{}, m{}, m{"hard": "xhigh"}, m{"effort": "recommended"}, m{"effort": "ultra", "hard": "xhigh"}} {
		if got := told(wrong); got != "none told" {
			t.Errorf("%v: %v", wrong, got)
		}
	}
}

// Whom a gasho-daemon has give the work, and the effort it holds a candidate of a role to, without settings
// (4rtofl/Gasho.Epic#2269) are told as it says them.
func TestTheCommanderAndTheEffortOfACandidateInTheOrchestrationDefaultsAreTold(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.121.0")
	type m = map[string]any
	for _, commander := range []m{
		{"agent": "antigravity", "model": "gemini-4-neon"},
		{"agent": "codex"},
		{"agent": "claude", "account": "api-1", "model": "提供元/モデル 5 (beta)"},
	} {
		candidates := []any{m{"agent": "claude", "model": "opus"}}
		for _, effort := range []string{"recommended", "none", "low", "medium", "high", "xhigh", "max"} {
			candidates = append(candidates, m{"agent": "codex", "model": "gpt-6-luna", "effort": effort})
		}
		defaults := m{"commander": commander, "models": []any{}, "roles": []any{m{"name": "軽量作業", "candidates": candidates}}}
		daemon.send(m{"type": "capabilities", "canLaunch": true, "orchestrationDefaults": defaults})
		if got := browser.next("machine")["machine"].(m)["orchestrationDefaults"]; !reflect.DeepEqual(got, defaults) {
			t.Errorf("%v: %v", commander, got)
		}
	}
}

// A commander or an effort of a candidate that is not as expected is left out alone: the candidate, the others, the
// roles and the models stay.
func TestACommanderOrAnEffortOfACandidateNotAsExpectedIsLeftOutOfTheOrchestrationDefaultsAlone(t *testing.T) {
	h := start(t)
	_, daemon, browser, _ := h.registered("1.121.0")
	type m = map[string]any
	commander := m{"agent": "antigravity", "model": "gemini-4-neon"}
	// said is the defaults with this commander and this effort of the first candidate, either of which may be absent.
	const absent = "absent"
	said := func(commander, effort any) m {
		first := m{"agent": "codex", "model": "gpt-6-luna"}
		if effort != absent {
			first["effort"] = effort
		}
		defaults := m{
			"models": []any{m{"agent": "claude", "model": "opus", "tags": []any{"複雑なコード"}, "note": ""}},
			"roles": []any{
				m{"name": "軽量作業", "candidates": []any{first, m{"agent": "claude", "model": "opus", "effort": "high"}}},
				m{"name": "実装", "candidates": []any{m{"agent": "claude", "model": "opus"}}},
			},
		}
		if commander != absent {
			defaults["commander"] = commander
		}
		return defaults
	}
	told := func(defaults m) any {
		t.Helper()
		daemon.send(m{"type": "capabilities", "canLaunch": true, "orchestrationDefaults": defaults})
		return browser.next("machine")["machine"].(m)["orchestrationDefaults"]
	}
	for _, wrong := range []any{
		nil, "claude", []any{}, m{}, m{"model": "opus"}, m{"agent": "gemini", "model": "gemini-4-neon"},
		m{"agent": "claude", "model": nil}, m{"agent": "claude", "model": "son net"}, m{"agent": "claude", "account": ""},
	} {
		if got, want := told(said(wrong, "xhigh")), said(absent, "xhigh"); !reflect.DeepEqual(got, want) {
			t.Errorf("commander %v: %v", wrong, got)
		}
	}
	for _, wrong := range []any{nil, "ultra", "", 5, m{}} {
		if got, want := told(said(commander, wrong)), said(commander, absent); !reflect.DeepEqual(got, want) {
			t.Errorf("effort %v: %v", wrong, got)
		}
	}
	// A field of a commander this Gasho server does not know is left out as any other is.
	if got, want := told(said(m{"agent": "codex", "since": 1}, "xhigh")), said(m{"agent": "codex"}, "xhigh"); !reflect.DeepEqual(got, want) {
		t.Errorf("a field not known: %v", got)
	}
}
