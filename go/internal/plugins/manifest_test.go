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
	if err == nil || err.Error() != "このプラグインはプラグインの API 1.99 が要りますが、この Gasho は 1.30 までです。" {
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
	says(bad(`{"api":"2.0"}`, "hello", all), "API 2.0")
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
	says(bad(`{"api":"1.31"}`, "hello", all), "API 1.31")
	says(bad(`{"api":"1.31"}`, "hello", all), "この Gasho は 1.30 までです")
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
