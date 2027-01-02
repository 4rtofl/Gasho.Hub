// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"encoding/json"
	"strings"
	"testing"
)

// value reads JSON as CheckManifest takes it.
func value(t *testing.T, s string) any {
	t.Helper()
	v, err := Decode([]byte(s))
	if err != nil {
		t.Fatalf("%s: %v", s, err)
	}
	return v
}

func text(t *testing.T, v any) string {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return string(b)
}

func files(names ...string) map[string]bool {
	out := map[string]bool{}
	for _, n := range names {
		out[n] = true
	}
	return out
}

func TestVersionsAreOrdered(t *testing.T) {
	for _, c := range []struct {
		a, b string
		want int
	}{
		{"1.2.0", "1.10.0", -1}, {"1.2.0-beta.1", "1.2.0", -1}, {"1.2.0", "1.2.0", 0}, {"1.2.0-a", "1.2.0-b", -1},
		// apps/hub/test/catalog.test.ts:111 (4rtofl/Gasho.Legacy 3cbef57).
		{"2.0.0", "1.99.99", 1}, {"1.0.0", "1.0.0", 0}, {"1.0.0-beta.1", "1.0.0", -1},
	} {
		if got := CompareVersions(c.a, c.b); got != c.want {
			t.Errorf("%s %s: %d", c.a, c.b, got)
		}
	}
	if !IsPluginVersion("1.2.0-beta.1") || IsPluginVersion("1.2") {
		t.Error("IsPluginVersion")
	}
}

func TestAManifestIsChecked(t *testing.T) {
	fs := files("web.js", "gasho-plugin.json")
	_, err := CheckManifest(value(t, `{"id":"hello","name":" Hello ","version":"1.0.0","api":"1.0","web":{"js":"web.js"},"methods":{"x":{"kind":"read","timeoutSeconds":1.5}}}`), "hello", fs)
	if err == nil || err.Error() != "methods があるのに daemon がありません。" {
		t.Errorf("%v", err)
	}
	ok, err := CheckManifest(value(t, `{"id":"hello","name":" Hello ","version":"1.0.0","api":"1.0","web":{"js":"web.js"}}`), "hello", fs)
	if err != nil || text(t, ok) != `{"id":"hello","name":"Hello","version":"1.0.0","api":"1.0","web":{"js":"web.js"}}` {
		t.Errorf("%s %v", text(t, ok), err)
	}
	_, err = CheckManifest(value(t, `{"id":"hello","name":"x","version":"1.0.0","api":"1.99","web":{"js":"web.js"}}`), "", fs)
	if err == nil || err.Error() != "このプラグインはプラグインの API 1.99 が要りますが、この Gasho は 1.31 までです。" {
		t.Errorf("%v", err)
	}
	if got := SettingProblem(value(t, `{"type":"number","min":1}`), value(t, `0`), true); got != "1 以上にしてください。" {
		t.Errorf("%q", got)
	}
}

// apps/hub/test/plugins.test.ts:109 (4rtofl/Gasho.Legacy 3cbef57).
func TestSettingProblemChecksValuesAgainstTheirSettings(t *testing.T) {
	n := value(t, `{"type":"number","scope":"server","label":"n","min":0,"max":10}`)
	if SettingProblem(n, value(t, "5"), true) != "" || !strings.Contains(SettingProblem(n, value(t, "11"), true), "10 以下") ||
		!strings.Contains(SettingProblem(n, value(t, `"5"`), true), "数") {
		t.Error("number")
	}
	s := value(t, `{"type":"select","scope":"server","label":"s","options":[{"value":"a","label":"A"}]}`)
	if SettingProblem(s, "a", true) != "" || SettingProblem(s, "b", true) == "" || SettingProblem(s, nil, false) == "" {
		t.Error("select")
	}
	if v, ok := SettingValue(n, nil, false); ok || v != nil {
		t.Error("no default")
	}
	d := value(t, `{"type":"string","scope":"server","label":"d","default":"x","maxLength":2}`)
	if v, ok := SettingValue(d, "long", true); !ok || v != "x" {
		t.Errorf("%v", v)
	}
}

// manifest is plugins.test.ts's manifest.
const manifest = `{
	"id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.2",
	"web": { "js": "web.js", "css": "web.css" },
	"daemon": { "js": "daemon.js" },
	"methods": { "greet": { "kind": "read" }, "save": { "kind": "write", "timeoutSeconds": 30 } },
	"settings": {
		"interval": { "type": "number", "scope": "server", "label": "間隔", "default": 60, "min": 0, "max": 3600 },
		"compact": { "type": "boolean", "scope": "browser", "label": "詰めて出す" }
	}
}`

// with is base with the keys of extra (null: the key left out).
func with(t *testing.T, base, extra string) any {
	t.Helper()
	b := value(t, base).(*Object)
	out := NewObject()
	for _, k := range b.keys {
		out.Set(k, b.values[k])
	}
	e := value(t, extra).(*Object)
	for _, k := range e.keys {
		if e.values[k] == nil {
			i := indexOf(out.keys, k)
			if i >= 0 {
				out.keys = append(out.keys[:i], out.keys[i+1:]...)
				delete(out.values, k)
			}
			continue
		}
		out.Set(k, e.values[k])
	}
	return out
}

func indexOf(list []string, s string) int {
	for i, x := range list {
		if x == s {
			return i
		}
	}
	return -1
}

// apps/hub/test/plugins.test.ts:55 (4rtofl/Gasho.Legacy 3cbef57). undefined in the TypeScript test is null here: the
// key is left out.
func TestCheckManifestTakesAGoodManifestAndSaysWhatIsWrongWithABadOne(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js")
	ok, err := CheckManifest(value(t, manifest), "hello", all)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, ok); got != `{"id":"hello","name":"Hello","version":"1.0.0","api":"1.2","web":{"js":"web.js","css":"web.css"},"daemon":{"js":"daemon.js"},"methods":{"greet":{"kind":"read"},"save":{"kind":"write","timeoutSeconds":30}},"settings":{"interval":{"type":"number","scope":"server","label":"間隔","default":60,"min":0,"max":3600},"compact":{"type":"boolean","scope":"browser","label":"詰めて出す"}}}` {
		t.Errorf("%s", got)
	}
	// A number of seconds with a fraction is still taken, as a whole number of at least 1.
	for tm, whole := range map[string]string{"1.005": "1", "2.5": "3", "0.4": "1", "119.6": "120", "120.0": "120"} {
		m, err := CheckManifest(with(t, manifest, `{"methods":{"save":{"kind":"write","timeoutSeconds":`+tm+`}}}`), "hello", all)
		if err != nil {
			t.Fatal(err)
		}
		methods, _ := m.Get("methods")
		save, _ := get(methods, "save")
		if ts, _ := get(save, "timeoutSeconds"); text(t, ts) != whole {
			t.Errorf("%s: %v", tm, ts)
		}
	}
	if ok.Has("genre") {
		t.Error("genre")
	}
	// A genre is kept whatever its id, as long as it is of the right form: which genres there are is up to the
	// catalog.
	g, err := CheckManifest(with(t, manifest, `{"genre":"devtools"}`), "hello", all)
	if genre, _ := g.Get("genre"); err != nil || genre != "devtools" {
		t.Errorf("%v %v", genre, err)
	}
	bad := func(extra, folder string, fs map[string]bool) string {
		_, err := CheckManifest(with(t, manifest, extra), folder, fs)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	says := func(said, part string) {
		t.Helper()
		if !strings.Contains(said, part) {
			t.Errorf("%q should say %q", said, part)
		}
	}
	says(bad(`{"id":"Hello"}`, "hello", all), "id")
	says(bad(`{}`, "other", all), "フォルダーの名前")
	// 2.x is of a plugin without parts of 1.x (TestAPluginWithoutPartsOf1xMaySayThePluginAPI2AsItsAPI).
	says(bad(`{"api":"2.0"}`, "hello", all), "api を 2.0 にするときは書けません")
	// 1.23 brought the chats and the conversation parts of the web part (4rtofl/Gasho.Epic#176).
	if said := bad(`{"api":"1.23"}`, "hello", all); said != "" {
		t.Errorf("api 1.23: %s", said)
	}
	// 1.24 brought useResumeSession, which sends session.resume with the permission session.launch (4rtofl/Gasho.Epic#209).
	if said := bad(`{"api":"1.24","permissions":["session.launch"]}`, "hello", all); said != "" {
		t.Errorf("api 1.24: %s", said)
	}
	// 1.25 brought the attachment viewers of the web part (4rtofl/Gasho.Epic#162).
	if said := bad(`{"api":"1.25"}`, "hello", all); said != "" {
		t.Errorf("api 1.25: %s", said)
	}
	// 1.26 brought the agent antigravity to useLaunchSession, under the permission session.launch (4rtofl/Gasho.Epic#79).
	if said := bad(`{"api":"1.26","permissions":["session.launch"]}`, "hello", all); said != "" {
		t.Errorf("api 1.26: %s", said)
	}
	// 1.27 brought the plugin's copies of a body's images to the web part's Markdown (4rtofl/Gasho.Epic#240).
	if said := bad(`{"api":"1.27"}`, "hello", all); said != "" {
		t.Errorf("api 1.27: %s", said)
	}
	// 1.28 brought the checkboxes of task lists that the web part's Markdown lets be pressed (4rtofl/Gasho.Epic#245).
	if said := bad(`{"api":"1.28"}`, "hello", all); said != "" {
		t.Errorf("api 1.28: %s", said)
	}
	// 1.29 brought the place at the foot of an AI Response card (replyCardEnd, 4rtofl/Gasho.Epic#471), and 1.30 the
	// model and effort buttons of MessageInput (4rtofl/Gasho.Epic#649).
	for _, api := range []string{"1.29", "1.30"} {
		if said := bad(`{"api":"`+api+`"}`, "hello", all); said != "" {
			t.Errorf("api %s: %s", api, said)
		}
	}
	// 1.31 brought ctx.session.run of the daemon part (4rtofl/Gasho.Epic#1043).
	if said := bad(`{"api":"1.31"}`, "hello", all); said != "" {
		t.Errorf("api 1.31: %s", said)
	}
	says(bad(`{"api":"1.32"}`, "hello", all), "API 1.32")
	says(bad(`{"api":"1.32"}`, "hello", all), "この Gasho は 1.31 までです")
	says(bad(`{"version":"1"}`, "hello", all), "version")
	says(bad(`{"genre":"Dev Tools"}`, "hello", all), "genre")
	says(bad(`{"genre":["devtools"]}`, "hello", all), "genre")
	says(bad(`{"web":{"js":"../x.js"}}`, "hello", all), "web.js")
	says(bad(`{}`, "hello", files("gasho-plugin.json", "web.js", "web.css")), "daemon.js のファイル（daemon.js）がありません")
	says(bad(`{"web":null,"daemon":null}`, "hello", all), "web・daemon・theme")
	says(bad(`{"methods":{"go":{"kind":"maybe"}}}`, "hello", all), "kind")
	says(bad(`{"permissions":["root"]}`, "hello", all), "permissions")
	// The permission terminal is of the plugin API 1.22.
	says(bad(`{"api":"1.21","permissions":["terminal"]}`, "hello", all), "api を 1.22 以上")
	term, err := CheckManifest(with(t, manifest, `{"api":"1.22","permissions":["terminal","terminal"]}`), "hello", all)
	if err != nil || !HasPermission(term, "terminal") || HasPermission(term, "session.input") || HasPermission(nil, "terminal") {
		t.Errorf("terminal: %v", err)
	}
	if perms, _ := term.Get("permissions"); len(perms.([]any)) != 1 {
		t.Errorf("terminal kept once: %v", perms)
	}
	says(bad(`{"settings":{"x":{"type":"select","scope":"server","label":"x","options":[]}}}`, "hello", all), "options")

	// A theme alone is a plugin (API 1.6). Only Gasho's names, and values that stay one CSS value.
	theme := `{"id":"hello","name":"Hello","version":"1.0.0","api":"1.6","theme":{"background":" #10141c ","neutral-950":"oklch(0.2 0 0)"}}`
	onlyManifest := files("gasho-plugin.json")
	th, err := CheckManifest(value(t, theme), "hello", onlyManifest)
	if err != nil {
		t.Fatal(err)
	}
	if got, _ := th.Get("theme"); text(t, got) != `{"background":"#10141c","neutral-950":"oklch(0.2 0 0)"}` {
		t.Errorf("%s", text(t, got))
	}
	badTheme := func(extra string) string {
		_, err := CheckManifest(with(t, theme, extra), "hello", onlyManifest)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	says(badTheme(`{"api":"1.5"}`), "api を 1.6 以上")
	says(badTheme(`{"theme":{}}`), "1つ以上")
	says(badTheme(`{"theme":{"color-white":"#fff"}}`), "color-white という名前はありません")
	says(badTheme(`{"theme":{"__proto__":"#fff"}}`), "__proto__ という名前はありません")
	says(badTheme(`{"theme":{"background":"red; color: blue"}}`), "theme.background")
	says(badTheme(`{"theme":{"background":"#000 } body { display: none"}}`), "theme.background")
	says(badTheme(`{"theme":{"background":"`+strings.Repeat("x", 65)+`"}}`), "theme.background")
}

// 12 (4rtofl/Gasho.Hub#403). A plugin without parts of 1.x may say the plugin API 2 as its api, up to the one its parts
// may be built for, so that a Gasho without it does not take the plugin.
func TestAPluginWithoutPartsOf1xMaySayThePluginAPI2AsItsAPI(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "daemon.js", "daemon.wasm", "hub.wasm")
	const (
		wasm  = `{"id":"hello","name":"Hello","version":"1.0.0","api":"2.2","wasm":{"api":"2.2","daemon":"daemon.wasm","hub":"hub.wasm"}}`
		theme = `{"id":"hello","name":"Hello","version":"1.0.0","api":"2.2","theme":{"background":"#10141c"}}`
	)
	for _, c := range []struct{ base, extra, says string }{
		{wasm, `{}`, ""},
		{wasm, `{"api":"2.0","wasm":{"api":"2.0","daemon":"daemon.wasm"}}`, ""},
		{wasm, `{"theme":{"background":"#10141c"}}`, ""},
		{wasm, `{"methods":{"list":{"kind":"read"}},"settings":{"n":{"type":"number","scope":"server","label":"n"}}}`, ""},
		{theme, `{}`, ""},
		{theme, `{"api":"2.0"}`, ""},
		{wasm, `{"api":"2.3","wasm":{"api":"2.3","daemon":"daemon.wasm"}}`, ""},
		{theme, `{"api":"2.3"}`, ""},
		{wasm, `{"api":"2.4"}`, "このプラグインはプラグインの API 2.4 が要りますが、この Gasho は 2.3 までです。"},
		{theme, `{"api":"2.4"}`, "このプラグインはプラグインの API 2.4 が要りますが、この Gasho は 2.3 までです。"},
		{theme, `{"api":"3.0"}`, "このプラグインはプラグインの API 3.0 が要りますが、この Gasho は 2.3 までです。"},
		{theme, `{"api":"0.9"}`, "API 0.9"},
		{theme, `{"api":"2"}`, "api は 1.0 の形で書いてください。"},
		{wasm, `{"api":"2.1"}`, "api（2.1）と wasm.api（2.2）を同じにしてください。"},
		{wasm, `{"wasm":{"api":"2.1","daemon":"daemon.wasm"}}`, "api（2.2）と wasm.api（2.1）を同じにしてください。"},
		{wasm, `{"web":{"js":"web.js"}}`, "web は、プラグインの API 1.x のものです。"},
		{wasm, `{"daemon":{"js":"daemon.js"}}`, "daemon は、プラグインの API 1.x のものです。"},
		{theme, `{"web":{"js":"web.js"}}`, "web は、プラグインの API 1.x のものです。"},
		// Its permissions of 1.x are where they were, all of them (terminal is of 1.22), and nowhere else.
		{wasm, `{"permissions":["session.input","session.launch","session.remove","worktree.remove","session.notification","terminal"]}`, ""},
		{wasm, `{"permissions":["process"]}`, "permissions に使えるのは"},
		{wasm, `{"wasm":{"api":"2.2","daemon":"daemon.wasm","permissions":["session.input"]}}`, "wasm.permissions に使えるのは"},
		// Of 1.x, wasm.api is any there is, as before.
		{wasm, `{"api":"1.21","web":{"js":"web.js"}}`, ""},
	} {
		m, err := CheckManifest(with(t, c.base, c.extra), "hello", all)
		switch {
		case c.says == "" && err != nil:
			t.Errorf("%s %s: %v", c.base, c.extra, err)
		case c.says != "" && (err == nil || !strings.Contains(err.Error(), c.says)):
			t.Errorf("%s %s: %v, not %q", c.base, c.extra, err, c.says)
		case c.says == "" && m == nil:
			t.Errorf("%s %s: no manifest", c.base, c.extra)
		}
	}
	m, err := CheckManifest(with(t, wasm, `{"permissions":["terminal"],"wasm":{"api":"2.2","daemon":"daemon.wasm","permissions":["github.read"]}}`), "hello", all)
	if err != nil || !HasPermission(m, "terminal") || text(t, Permissions(m)) != `["terminal","github.read"]` {
		t.Errorf("its permissions: %v %v", m, err)
	}
	// Whether a gasho-daemon runs it is by its plugin API 2, not by that of 1.x.
	state := func(extra string, status DaemonStatus) string {
		t.Helper()
		m, err := CheckManifest(with(t, wasm, extra), "hello", all)
		if err != nil {
			t.Fatal(err)
		}
		status.Plugins = map[string]PluginStatus{"hello": {State: "running"}}
		return DaemonStateOf(Entry{ID: "hello", Revision: &Revision{Manifest: m}}, true, true, &status).State
	}
	for _, c := range []struct {
		status DaemonStatus
		want   string
	}{
		{DaemonStatus{API: "1.31", WasmAPI: "2.2"}, "running"},
		{DaemonStatus{API: "1.31", WasmAPI: "2.3"}, "running"},
		{DaemonStatus{API: "1.31", WasmAPI: "2.1"}, "old"},
		{DaemonStatus{API: "1.31"}, "old"},
		{DaemonStatus{API: "2.2"}, "old"},
	} {
		if got := state(`{}`, c.status); got != c.want {
			t.Errorf("%+v: %s, not %s", c.status, got, c.want)
		}
	}
}

func TestDaemonsRunPluginsOfTheirAPI(t *testing.T) {
	if !Supports("1.22", "1.0") || !Supports("1.2x", "1.2") || Supports("1.1", "1.2") || Supports("2.0", "2.0") || Supports("x", "1.0") {
		t.Error("Supports")
	}
	if got := FileURL("a", "0123456789abcdef", "assets/x y.js"); got != "/plugins/a/0123456789abcdef/assets/x%20y.js" {
		t.Errorf("%s", got)
	}
}

func TestJSHelpers(t *testing.T) {
	if jsTrim("\ufeff a 　") != "a" || jsSlice("a😀b", 2) != "a" || jsSlice("a😀b", 3) != "a😀" || jsLen("😀") != 2 {
		t.Error("js")
	}
	if encodeURIComponent("é/ (x)!") != "%C3%A9%2F%20(x)!" {
		t.Error(encodeURIComponent("é/ (x)!"))
	}
	if !equal(value(t, `{"a":[1,"x"],"b":null}`), value(t, `{"b":null,"a":[1,"x"]}`)) || equal(value(t, "1"), value(t, "1.0")) {
		t.Error("equal")
	}
	if _, err := Decode([]byte(`{} x`)); err == nil {
		t.Error("trailing")
	}
}

// wasmManifest is a plugin of the plugin API 1.x with its 2.x part (gasho-plugin.json `wasm`, 4rtofl/Gasho.Epic#1174):
// word-meaning as it moves to wasm.
const wasmManifest = `{
	"id": "hello", "name": "Hello", "version": "1.1.0", "api": "1.21",
	"web": { "js": "web.js", "css": "web.css" },
	"daemon": { "js": "daemon.js" },
	"methods": { "meaning": { "kind": "read", "timeoutSeconds": 60 } },
	"wasm": {
		"api": "2.0",
		"daemon": "daemon.wasm",
		"app": "app.wasm",
		"permissions": ["process"],
		"commands": ["claude"],
		"contributes": {
			"answerSelection": [{ "id": "meaning", "label": "意味を調べる", "parts": ["app", "daemon"] }]
		}
	}
}`

// A plugin with its 2.x part (4rtofl/Gasho.Hub#334) is taken with it, as it was written, beside its 1.x part; one whose
// 2.x part is not right is refused, with why.
func TestAManifestWithAWasmPartIsTakenAndOneThatIsNotRightIsRefused(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm", "app.wasm", "hub.wasm")
	m, err := CheckManifest(value(t, wasmManifest), "hello", all)
	if err != nil {
		t.Fatal(err)
	}
	if got := text(t, m); got != `{"id":"hello","name":"Hello","version":"1.1.0","api":"1.21","web":{"js":"web.js","css":"web.css"},"daemon":{"js":"daemon.js"},"methods":{"meaning":{"kind":"read","timeoutSeconds":60}},"wasm":{"api":"2.0","daemon":"daemon.wasm","app":"app.wasm","permissions":["process"],"commands":["claude"],"contributes":{"answerSelection":[{"id":"meaning","label":"意味を調べる","parts":["app","daemon"]}]}}}` {
		t.Errorf("%s", got)
	}
	// Its 1.x permissions stay as they were: process is of the 2.x part only.
	if HasPermission(m, "process") {
		t.Error("process is not a permission of the 1.x part")
	}
	if !WasmHasPermission(m, "process") || WasmHasPermission(m, "terminal") || WasmHasPermission(nil, "process") {
		t.Error("WasmHasPermission")
	}
	// A plugin of the 2.x part alone, with methods for it: no web, daemon or theme of 1.x.
	only := `{"id":"hello","name":"Hello","version":"1.1.0","api":"1.21","methods":{"meaning":{"kind":"read"}},"wasm":{"api":"2.0","daemon":"daemon.wasm"}}`
	if _, err := CheckManifest(value(t, only), "hello", all); err != nil {
		t.Errorf("2.x alone: %v", err)
	}
	// 2.0 and the 2.0 of the hub part too.
	for _, extra := range []string{
		`{"wasm":{"api":"2.0","hub":"hub.wasm"}}`,
		`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process","process"],"commands":["git","claude","git"]}}`,
		`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process"]}}`,
		`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":[]}}`,
	} {
		if _, err := CheckManifest(with(t, wasmManifest, extra), "hello", all); err != nil {
			t.Errorf("%s: %v", extra, err)
		}
	}
	once, _ := CheckManifest(with(t, wasmManifest, `{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process","process"],"commands":["git","claude","git"]}}`), "hello", all)
	if w, _ := once.Get("wasm"); text(t, w) != `{"api":"2.0","daemon":"daemon.wasm","permissions":["process"],"commands":["git","claude"]}` {
		t.Errorf("kept once: %s", text(t, w))
	}

	bad := func(extra string, fs map[string]bool) string {
		_, err := CheckManifest(with(t, wasmManifest, extra), "hello", fs)
		if err == nil {
			return ""
		}
		return err.Error()
	}
	says := func(said, part string) {
		t.Helper()
		if !strings.Contains(said, part) {
			t.Errorf("%q should say %q", said, part)
		}
	}
	// Its files must be there.
	says(bad(`{}`, files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "app.wasm")), "daemon.wasm のファイル（daemon.wasm）がありません")
	says(bad(`{}`, files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm")), "app.wasm のファイル（app.wasm）がありません")
	says(bad(`{"wasm":{"api":"2.0","hub":"../hub.wasm"}}`, all), "hub.wasm のファイルの指定")
	says(bad(`{"wasm":{"api":"2.0"}}`, all), "wasm に daemon・hub・app のどれか")
	says(bad(`{"wasm":"daemon.wasm"}`, all), "wasm が正しくありません")
	// Up to the plugin API 2.3.
	says(bad(`{"wasm":{"api":"2.4","daemon":"daemon.wasm"}}`, all), "プラグインの API 2.4 が要りますが、この Gasho は 2.3 までです")
	says(bad(`{"wasm":{"api":"3.0","daemon":"daemon.wasm"}}`, all), "API 3.0")
	says(bad(`{"wasm":{"api":"1.21","daemon":"daemon.wasm"}}`, all), "wasm.api は 2.0 の形")
	says(bad(`{"wasm":{"daemon":"daemon.wasm"}}`, all), "wasm.api は 2.0 の形")
	// process only, and commands only with it.
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["terminal"]}}`, all), "wasm.permissions に使えるのは process だけ")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process","session.input"]}}`, all), "wasm.permissions に使えるのは process だけ")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","commands":["claude"]}}`, all), "commands は、wasm.permissions に process があるときだけ")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":[],"commands":["claude"]}}`, all), "commands は、wasm.permissions に process があるときだけ")
	// A command is a name, not a path or a line.
	for _, c := range []string{`"/usr/bin/claude"`, `"../claude"`, `""`, `"claude --yes"`, `1`} {
		says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","permissions":["process"],"commands":[`+c+`]}}`, all), "wasm.commands")
	}
	// Its contributes: lists of items with ids of their own, drawn by parts it has.
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":[]}}`, all), "wasm.contributes")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":{"id":"x"}}}}`, all), "wasm.contributes.answerSelection")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"label":"x"}]}}}`, all), "wasm.contributes.answerSelection の id")
	for _, id := range []string{`"Meaning"`, `"a_b"`, `""`, `"` + strings.Repeat("a", 65) + `"`, `1`} {
		says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":`+id+`}]}}}`, all), "wasm.contributes.answerSelection の id")
	}
	if said := bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"1"},{"id":"`+strings.Repeat("a", 64)+`"}]}}}`, all); said != "" {
		t.Errorf("ids of 1 and 64: %s", said)
	}
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"a"},{"id":"a"}]}}}`, all), "wasm.contributes.answerSelection の id（a）が重なっています")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"a","parts":["hub"]}]}}}`, all), "hub の part がありません")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"a","parts":["web"]}]}}}`, all), "parts")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"a","parts":[]}]}}}`, all), "parts")
	says(bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"x":[{"id":"a","label":"`+strings.Repeat("x", 70*1024)+`"}]}}}`, all), "64KB")
	// The same id in two kinds is fine: a view is found by its kind and id.
	if said := bad(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","contributes":{"answerSelection":[{"id":"a"}],"sessionPanel":[{"id":"a"}]}}}`, all); said != "" {
		t.Errorf("two kinds: %s", said)
	}
	// process stays out of the 1.x permissions, which a Gasho server that knows no wasm checks.
	says(bad(`{"permissions":["process"]}`, all), "permissions に使えるのは")
}

// The plugin API 2.1 (4rtofl/Gasho.Hub#400): its five permissions are taken in wasm.permissions with process, of a
// plugin built for 2.1 or newer; one of 2.0 that asks for them is told to be of 2.1.
func TestThePermissionsOfPluginAPI21AreTakenOfAPluginBuiltForItAlone(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm", "app.wasm")
	check := func(wasm string) (*Object, error) {
		return CheckManifest(with(t, wasmManifest, `{"wasm":`+wasm+`}`), "hello", all)
	}
	refused := func(wasm string, says ...string) {
		t.Helper()
		_, err := check(wasm)
		if err == nil {
			t.Errorf("%s: taken", wasm)
			return
		}
		for _, part := range says {
			if !strings.Contains(err.Error(), part) {
				t.Errorf("%s: %q should say %q", wasm, err, part)
			}
		}
	}

	every := `{"api":"2.1","daemon":"daemon.wasm","permissions":["process","github.read","github.write","files.read","session.read","session.ask"],"commands":["git"]}`
	m, err := check(every)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := m.Get("wasm"); text(t, w) != every {
		t.Errorf("kept: %s", text(t, w))
	}
	// 2.1 asks for none of them by itself.
	if _, err := check(`{"api":"2.1","daemon":"daemon.wasm"}`); err != nil {
		t.Errorf("2.1 with no permissions: %v", err)
	}
	for _, p := range []string{"github.read", "github.write", "files.read", "session.read", "session.ask"} {
		if m, err := check(`{"api":"2.1","daemon":"daemon.wasm","permissions":["` + p + `"]}`); err != nil || !WasmHasPermission(m, p) {
			t.Errorf("%s of 2.1: %v", p, err)
		}
		refused(`{"api":"2.0","daemon":"daemon.wasm","permissions":["process","`+p+`"]}`, p, "wasm.api を 2.1 以上にしてください")
		// Of the 2.x part alone, as process is.
		if _, err := CheckManifest(with(t, wasmManifest, `{"permissions":["`+p+`"]}`), "hello", all); err == nil {
			t.Errorf("%s in permissions: taken", p)
		}
	}
	refused(`{"api":"2.1","daemon":"daemon.wasm","permissions":["github.admin"]}`, "wasm.permissions に使えるのは", "process", "session.ask")
	refused(`{"api":"2.1","daemon":"daemon.wasm","permissions":["terminal"]}`, "wasm.permissions に使えるのは")
}

// What the plugin API 2.2 adds to wasm.contributes (4rtofl/Gasho.Hub#402) is taken of a plugin built for 2.2 or newer, as
// it was written; one of 2.1 that has it is told to be of 2.2. What no plugin API names is still taken of any.
func TestWhatPluginAPI22AddsToContributesIsTakenOfAPluginBuiltForItAlone(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm", "hub.wasm", "app.wasm")
	check := func(api, part, contributes string) (string, string) {
		m, err := CheckManifest(with(t, wasmManifest, `{"wasm":{"api":"`+api+`","`+part+`":"`+part+`.wasm","contributes":`+contributes+`}}`), "hello", all)
		if err != nil {
			return "", err.Error()
		}
		w, _ := m.Get("wasm")
		c, _ := get(w, "contributes")
		return text(t, c), ""
	}
	for _, c := range []struct{ contributes, names string }{
		{`{"sessionHeader":[{"id":"session-header"}]}`, "wasm.contributes.sessionHeader"},
		{`{"worktreeTabs":[{"id":"worktree-tabs"}]}`, "wasm.contributes.worktreeTabs"},
		{`{"sessionPanel":[{"id":"a"},{"id":"b","order":10}]}`, "wasm.contributes.sessionPanel の b の order"},
		{`{"sessionPanel":[{"id":"a","title":"説明"}]}`, "wasm.contributes.sessionPanel の a の title"},
		{`{"sessionPanel":[{"id":"a","when":"github"}]}`, "wasm.contributes.sessionPanel の a の when"},
		{`{"sessionPanel":[{"id":"a","opens":"b"}]}`, "wasm.contributes.sessionPanel の a の opens"},
		{`{"sessionPanel":[{"id":"a","agents":["claude","codex","antigravity"]}]}`, "wasm.contributes.sessionPanel の a の agents"},
		{`{"page":[{"id":"main","layout":"full"}]}`, "wasm.contributes.page の main の layout"},
		{`{"homeTile":[{"id":"t","after":"sessions"}]}`, "wasm.contributes.homeTile の t の after"},
		{`{"homeTile":[{"id":"t","size":"small"}]}`, "wasm.contributes.homeTile の t の size"},
		{`{"homeTile":[{"id":"t","tall":true}]}`, "wasm.contributes.homeTile の t の tall"},
	} {
		if kept, wrong := check("2.2", "daemon", c.contributes); wrong != "" || kept != c.contributes {
			t.Errorf("%s of 2.2: %s %s", c.contributes, kept, wrong)
		}
		for _, api := range []string{"2.0", "2.1"} {
			if _, wrong := check(api, "daemon", c.contributes); !strings.HasPrefix(wrong, c.names+" は、プラグインの API 2.2 からです。") || !strings.Contains(wrong, "wasm.api を 2.2 以上にしてください") {
				t.Errorf("%s of %s: %q", c.contributes, api, wrong)
			}
		}
	}
	// One of the daemon part's, for the whole plugin.
	for _, place := range []string{"sessionHeader", "worktreeTabs"} {
		if _, wrong := check("2.2", "daemon", `{"`+place+`":[{"id":"a"},{"id":"b"}]}`); !strings.Contains(wrong, "wasm.contributes."+place+" に書けるのは 1 つだけです") {
			t.Errorf("two of %s: %q", place, wrong)
		}
		if _, wrong := check("2.2", "hub", `{"`+place+`":[{"id":"a"}]}`); !strings.Contains(wrong, "daemon の part がありません") {
			t.Errorf("%s without a daemon part: %q", place, wrong)
		}
	}
	// The same names elsewhere, and names of none.
	other := `{"answerSelection":[{"id":"a","order":1,"title":"x","size":"y"}],"someday":[{"id":"a","x":1}],"page":[{"id":"main","label":"x","y":2}]}`
	if kept, wrong := check("2.0", "daemon", other); wrong != "" || kept != other {
		t.Errorf("names of no plugin API: %s %s", kept, wrong)
	}
}

// What the plugin API 2.3 adds to wasm.contributes (4rtofl/Gasho.Hub#440), the groups of the buttons in the header of a
// session, is taken of a plugin built for 2.3, as it was written; one of 2.2 or older that has it is told to be of 2.3.
func TestWhatPluginAPI23AddsToContributesIsTakenOfAPluginBuiltForItAlone(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm", "app.wasm")
	check := func(api, contributes string) (string, string) {
		m, err := CheckManifest(with(t, wasmManifest, `{"wasm":{"api":"`+api+`","daemon":"daemon.wasm","contributes":`+contributes+`}}`), "hello", all)
		if err != nil {
			return "", err.Error()
		}
		w, _ := m.Get("wasm")
		c, _ := get(w, "contributes")
		return text(t, c), ""
	}
	for _, c := range []struct{ contributes, names string }{
		{`{"sessionPanelGroups":[{"id":"github","label":"GitHub","icon":"github","title":"GitHub のパネルを開く","order":300}],` +
			`"sessionPanel":[{"id":"issues","label":"Issues","icon":"circle-dot","order":300,"when":"github","group":"github"}]}`, "wasm.contributes.sessionPanelGroups"},
		{`{"sessionPanelGroups":[{"id":"github","label":"GitHub"},{"id":"tools","label":"道具"}]}`, "wasm.contributes.sessionPanelGroups"},
		{`{"sessionPanel":[{"id":"a"},{"id":"b","group":"github"}]}`, "wasm.contributes.sessionPanel の b の group"},
	} {
		if kept, wrong := check("2.3", c.contributes); wrong != "" || kept != c.contributes {
			t.Errorf("%s of 2.3: %s %s", c.contributes, kept, wrong)
		}
		for _, api := range []string{"2.0", "2.1", "2.2"} {
			if _, wrong := check(api, c.contributes); wrong != c.names+" は、プラグインの API 2.3 からです。wasm.api を 2.3 以上にしてください。" {
				t.Errorf("%s of %s: %q", c.contributes, api, wrong)
			}
		}
	}
	// The ids of the groups are as those of any other place.
	for _, id := range []string{`"GitHub"`, `"a_b"`, `""`, `"` + strings.Repeat("a", 65) + `"`, `1`} {
		if _, wrong := check("2.3", `{"sessionPanelGroups":[{"id":`+id+`,"label":"x"}]}`); !strings.Contains(wrong, "wasm.contributes.sessionPanelGroups の id は") {
			t.Errorf("the id %s: %q", id, wrong)
		}
	}
	if _, wrong := check("2.3", `{"sessionPanelGroups":[{"label":"x"}]}`); !strings.Contains(wrong, "wasm.contributes.sessionPanelGroups の id は") {
		t.Errorf("no id: %q", wrong)
	}
	if _, wrong := check("2.3", `{"sessionPanelGroups":[{"id":"a"},{"id":"a"}]}`); !strings.Contains(wrong, "wasm.contributes.sessionPanelGroups の id（a）が重なっています") {
		t.Errorf("the same id twice: %q", wrong)
	}
	// What 2.2 added is still of 2.2, and group elsewhere is a name of no plugin API.
	for api, contributes := range map[string]string{
		"2.2": `{"sessionHeader":[{"id":"h"}],"worktreeTabs":[{"id":"w"}],"sessionPanel":[{"id":"a","order":1,"title":"x","when":"github","agents":["claude"],"opens":"b"}],"page":[{"id":"main","layout":"full","group":"x"}],"homeTile":[{"id":"t","after":"sessions","size":"small","tall":true}]}`,
		"2.0": `{"answerSelection":[{"id":"a","group":"x"}],"sessionPanel":[{"id":"a","label":"x"}]}`,
	} {
		if kept, wrong := check(api, contributes); wrong != "" || kept != contributes {
			t.Errorf("%s of %s: %s %s", contributes, api, kept, wrong)
		}
	}
}

// The settings of a hub part (4rtofl/Gasho.Hub#335): in wasm.settings, of the scope hub alone, with keys of their own,
// for a plugin with a hub.wasm; a Gasho server that knows no wasm does not read them, and still refuses the scope hub in
// settings.
func TestTheSettingsOfAHubPartAreOfScopeHubInWasmSettings(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "daemon.wasm", "app.wasm", "hub.wasm")
	hub := `{"settings":{"color":{"label":"色","scope":"server","type":"string"}},` +
		`"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"number","default":20,"min":1}}}}`
	m, err := CheckManifest(with(t, wasmManifest, hub), "hello", all)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := m.Get("wasm"); text(t, w) != `{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"number","default":20,"min":1}}}` {
		t.Errorf("wasm: %s", text(t, w))
	}
	if s, _ := m.Get("settings"); text(t, s) != `{"color":{"label":"色","scope":"server","type":"string"}}` {
		t.Errorf("settings: %s", text(t, s))
	}
	keys := []string{}
	for _, k := range HubSettings(m).Keys() {
		keys = append(keys, k)
	}
	if strings.Join(keys, " ") != "limit" || HubSettings(nil).Len() != 0 {
		t.Errorf("HubSettings: %v", keys)
	}
	if spec, ok := SettingSpec(m, "limit"); !ok || ScopeOf(spec) != "hub" {
		t.Errorf("SettingSpec limit: %v %v", spec, ok)
	}
	if spec, ok := SettingSpec(m, "color"); !ok || ScopeOf(spec) != "server" {
		t.Errorf("SettingSpec color: %v %v", spec, ok)
	}
	if _, ok := SettingSpec(m, "nope"); ok {
		t.Error("SettingSpec nope")
	}

	says := func(extra, part string) {
		t.Helper()
		_, err := CheckManifest(with(t, wasmManifest, extra), "hello", all)
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%s: %v (should say %q)", extra, err, part)
		}
	}
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"server","type":"number"}}}}`, "wasm.settings.limit.scope は hub です")
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"browser","type":"number"}}}}`, "wasm.settings.limit.scope は hub です")
	says(`{"wasm":{"api":"2.0","daemon":"daemon.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"number"}}}}`, "wasm.settings は、wasm に hub があるときだけ")
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"scope":"hub","type":"number"}}}}`, "wasm.settings.limit.label")
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"color"}}}}`, "wasm.settings.limit")
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"1limit":{"label":"件数","scope":"hub","type":"number"}}}}`, "wasm.settings の名前（1limit）")
	says(`{"wasm":{"api":"2.0","hub":"hub.wasm","settings":[]}}`, "wasm.settings が正しくありません")
	says(`{"settings":{"limit":{"label":"件数","scope":"server","type":"number"}},"wasm":{"api":"2.0","hub":"hub.wasm","settings":{"limit":{"label":"件数","scope":"hub","type":"number"}}}}`,
		"wasm.settings の limit は settings にもあります")
	// The scope hub stays out of settings, which a Gasho server that knows no wasm checks.
	says(`{"settings":{"limit":{"label":"件数","scope":"hub","type":"number"}}}`, "settings.limit.scope は browser か server です")
}

// The contributions of a hub part to Gasho's own lists: session-list-rewind's (4rtofl/Gasho.Plugins#392).
func TestAHubPartsContributionsToTheSidebarAreTaken(t *testing.T) {
	all := files("gasho-plugin.json", "hub.wasm")
	rewind := `{"id":"session-list-rewind","name":"Rewind","version":"2.0.0","api":"1.21","wasm":{"api":"2.0","hub":"hub.wasm",` +
		`"contributes":{"sessionCategories":[{"id":"sessions","hideSessionTabs":true}],"page":[{"id":"main","label":"巻き戻し","parts":["hub"]}]}}}`
	m, err := CheckManifest(value(t, rewind), "session-list-rewind", all)
	if err != nil {
		t.Fatal(err)
	}
	if w, _ := m.Get("wasm"); text(t, w) != `{"api":"2.0","hub":"hub.wasm","contributes":{"sessionCategories":[{"id":"sessions","hideSessionTabs":true}],"page":[{"id":"main","label":"巻き戻し","parts":["hub"]}]}}` {
		t.Errorf("wasm: %s", text(t, w))
	}
	if WasmFile(m, "hub") != "hub.wasm" || WasmFile(m, "daemon") != "" || HasDaemonPart(m) || !HasHubPart(m) {
		t.Errorf("parts: %v %v %v", WasmFile(m, "hub"), HasDaemonPart(m), HasHubPart(m))
	}
}

// No plugin changes the permissions of a session (4rtofl/Gasho.Epic#1842): only the user does, on a screen. Neither
// the permissions of a plugin of 1.x nor those of a wasm part take it, alone or with others.
func TestNoPluginMayAskToSetThePermissionsOfASession(t *testing.T) {
	all := files("gasho-plugin.json", "web.js", "web.css", "daemon.js", "app.wasm", "daemon.wasm")
	for _, c := range []struct{ base, extra, want string }{
		{manifest, `{"permissions":["session.setPermissions"]}`, "permissions に使えるのは"},
		{manifest, `{"permissions":["session.input","session.setPermissions"]}`, "permissions に使えるのは"},
		{wasmManifest, `{"permissions":["session.setPermissions"]}`, "permissions に使えるのは"},
		{wasmManifest, `{"wasm":{"api":"2.1","daemon":"daemon.wasm","permissions":["session.setPermissions"]}}`, "wasm.permissions に使えるのは"},
	} {
		if _, err := CheckManifest(with(t, c.base, c.extra), "hello", all); err == nil || !strings.HasPrefix(err.Error(), c.want) {
			t.Errorf("%s: %v", c.extra, err)
		}
	}
	// The same manifests without it are taken: it is what they are refused for.
	for _, base := range []string{manifest, wasmManifest} {
		if _, err := CheckManifest(with(t, base, `{"permissions":["session.input"]}`), "hello", all); err != nil {
			t.Errorf("without it: %v", err)
		}
	}
}
