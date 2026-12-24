// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"cmp"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
)

// The plugin API this Gasho server serves: plugins written for 1.0 ... 1.APIMinor.
const (
	APIMajor = 1
	APIMinor = 31
	API      = "1.31"
)

// The plugin API 2 whose parts (gasho-plugin.json `wasm`, WebAssembly components) this Gasho server takes: 2.0 ...
// 2.WasmAPIMinor (4rtofl/Gasho.Epic#1174).
const (
	WasmAPIMajor = 2
	WasmAPIMinor = 2
	WasmAPI      = "2.2"
)

// WasmParts are the parts of plugin API 2, in the order they are told: daemon.wasm (gasho-daemon), hub.wasm
// (gasho-plugin-host) and app.wasm (an app, Gasho.GPUI).
var WasmParts = []string{"daemon", "hub", "app"}

// wasmPermissions are the permissions of plugin API 2 only (gasho-plugin.json `wasm.permissions`): a Gasho server that
// knows no plugin API 2 does not read them. Those of wasmPermissions21 are of plugins built for 2.1 or newer
// (4rtofl/Gasho.Epic#1673).
var (
	wasmPermissions   = []string{"process"}
	wasmPermissions21 = []string{"github.read", "github.write", "files.read", "session.read", "session.ask"}
)

// What plugin API 2.2 adds to gasho-plugin.json `wasm.contributes` (4rtofl/Gasho.Epic#1677): the places of the daemon part,
// each with one item for the whole plugin, and the fields of the items of other places. A plugin built for an older one
// that writes them is refused; what no plugin API names is taken as before, for the screens to read past.
var (
	contributesPlaces22 = []string{"sessionHeader", "worktreeTabs"}
	contributesFields22 = map[string][]string{
		"sessionPanel": {"order", "title", "when", "agents", "opens"},
		"page":         {"layout"},
		"homeTile":     {"after", "size", "tall"},
	}
)

const (
	// maxContributesBytes is gasho-plugin.json `wasm.contributes`, at most (as JSON).
	maxContributesBytes = 64 * 1024
	maxCommands         = 32
)

var permissions = []string{
	"session.input",
	"session.launch",
	"session.remove",
	"worktree.remove",
	"session.notification",
	// terminal opens the pty terminal of a session's folder (4rtofl/Gasho.Epic#84).
	"terminal",
}

// themeNames is the names a theme (P16) may set.
var themeNames = []string{
	"background", "foreground", "card", "card-foreground", "popover", "popover-foreground", "surface",
	"surface-raised", "surface-hover", "primary", "primary-foreground", "secondary", "secondary-foreground", "muted",
	"muted-foreground", "accent", "accent-foreground", "destructive", "border", "border-hover", "input", "ring",
	"sidebar", "sidebar-foreground", "sidebar-primary", "sidebar-primary-foreground", "sidebar-accent",
	"sidebar-accent-foreground", "sidebar-border", "sidebar-ring", "chart-1", "chart-2", "chart-3", "chart-4",
	"chart-5", "neutral-50", "neutral-100", "neutral-200", "neutral-300", "neutral-400", "neutral-500",
	"neutral-600", "neutral-700", "neutral-800", "neutral-900", "neutral-950", "radius",
}

const (
	// themeAPIMinor is the plugin API that brought themes.
	themeAPIMinor = 6
	// terminalAPIMinor is the plugin API that brought the permission terminal.
	terminalAPIMinor = 22
	themeValueMax    = 64
	// DefaultTimeoutSeconds is how long a method of a daemon part may take when its manifest does not say.
	DefaultTimeoutSeconds = 15
	// MaxTimeoutSeconds is the longest a method may take.
	MaxTimeoutSeconds = 120.0
)

// IsID is `^[a-z][a-z0-9-]{1,31}$`.
func IsID(s string) bool { return catalog.IsID(s) }

// IsPluginVersion is `^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.
func IsPluginVersion(s string) bool { return catalog.IsVersion(s) }

func isDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

func parseOr(s string) int64 {
	n, err := strconv.ParseInt(s, 10, 64)
	if err != nil {
		return math.MaxInt64
	}
	return n
}

// apiOf is `^(\d+)\.(\d+)$`.
func apiOf(api string) (int64, int64, bool) {
	a, b, ok := strings.Cut(api, ".")
	if !ok || !isDigits(a) || !isDigits(b) {
		return 0, 0, false
	}
	return parseOr(a), parseOr(b), true
}

// isKey is `^[A-Za-z][\w-]{0,63}$`.
func isKey(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	alpha := func(c byte) bool { return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' }
	if !alpha(s[0]) {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !alpha(c) && !(c >= '0' && c <= '9') && c != '_' && c != '-' {
			return false
		}
	}
	return true
}

// APIProblem is why this Gasho server cannot run a plugin written for the plugin API api ("" when it can): of 1.x, or of
// 2.x, which a plugin without parts of 1.x may say (4rtofl/Gasho.Hub#403).
func APIProblem(api any) string {
	s, _ := asString(api)
	major, minor, ok := apiOf(s)
	if !ok {
		return "api は 1.0 の形で書いてください。"
	}
	newest, newestMinor := API, int64(APIMinor)
	if major >= WasmAPIMajor {
		newest, newestMinor = WasmAPI, WasmAPIMinor
	}
	if major != APIMajor && major != WasmAPIMajor || minor > newestMinor {
		return fmt.Sprintf("このプラグインはプラグインの API %s が要りますが、この Gasho は %s までです。", s, newest)
	}
	return ""
}

// apiAtLeast says whether a plugin written for the plugin API api has what 1.minor brought: 2.x has all of it.
func apiAtLeast(api string, minor int64) bool {
	major, m, ok := apiOf(api)
	return ok && (major > APIMajor || m >= minor)
}

// CompareVersions orders two plugin versions ("1.2.0", "1.2.0-beta.1").
func CompareVersions(a, b string) int {
	parse := func(v string) ([3]float64, string) {
		var nums [3]float64
		i := 0
		for k := range 3 {
			start := i
			for i < len(v) && v[i] >= '0' && v[i] <= '9' {
				i++
			}
			if i == start || (k < 2 && (i >= len(v) || v[i] != '.')) {
				return [3]float64{}, ""
			}
			n, err := strconv.ParseFloat(v[start:i], 64)
			if err != nil {
				n = math.MaxFloat64
			}
			nums[k] = n
			if k < 2 {
				i++
			}
		}
		pre := ""
		if rest, ok := strings.CutPrefix(v[i:], "-"); ok {
			end := 0
			for end < len(rest) {
				c := rest[end]
				if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-') {
					break
				}
				end++
			}
			pre = rest[:end]
		}
		return nums, pre
	}
	x, xp := parse(a)
	y, yp := parse(b)
	for i := range 3 {
		if x[i] != y[i] {
			return cmp.Compare(x[i], y[i])
		}
	}
	// A pre-release comes before its release.
	switch {
	case xp == yp:
		return 0
	case xp == "":
		return 1
	case yp == "":
		return -1
	case xp < yp:
		return -1
	}
	return 1
}

// SafeRelative is a file of the plugin, relative to its folder ("hub.wasm", "wasm/app.wasm"): never one outside it.
func SafeRelative(p any) (string, bool) {
	s, ok := asString(p)
	if !ok || s == "" || jsLen(s) > 300 || strings.ContainsAny(s, "\x00\\") {
		return "", false
	}
	for part := range strings.SplitSeq(s, "/") {
		if part == "" || part == "." || part == ".." {
			return "", false
		}
	}
	return s, true
}

// isText is `typeof v === "string" && v.trim().length > 0 && v.length <= max`.
func isText(v any, present bool, max int) bool {
	s, ok := asString(v)
	return present && ok && jsTrim(s) != "" && jsLen(s) <= max
}

// settingError is what is wrong with the setting key of the settings under where ("settings", "wasm.settings"), whose
// scope is one of scopes ("" when nothing is).
func settingError(where, key string, specV any, scopes ...string) string {
	w := where + "." + key
	spec, ok := asObject(specV)
	if !ok {
		return w + " が正しくありません。"
	}
	if label, ok := spec.Get("label"); !isText(label, ok, 80) {
		return w + ".label を80文字までで書いてください。"
	}
	if d, ok := spec.Get("description"); ok {
		if s, isStr := asString(d); !isStr || jsLen(s) > 300 {
			return w + ".description は300文字までです。"
		}
	}
	scope, _ := spec.Get("scope")
	if s, _ := asString(scope); !slices.Contains(scopes, s) {
		return w + ".scope は " + strings.Join(scopes, " か ") + " です。"
	}
	d, hasDefault := spec.Get("default")
	typ, _ := spec.Get("type")
	t, _ := asString(typ)
	switch t {
	case "boolean":
		if _, isBool := d.(bool); hasDefault && !isBool {
			return w + ".default は true か false です。"
		}
		return ""
	case "number":
		for _, k := range []string{"default", "min", "max", "step"} {
			if v, ok := spec.Get(k); ok {
				if n, isNum := asNumber(v); !isNum || math.IsInf(n, 0) || math.IsNaN(n) {
					return fmt.Sprintf("%s.%s は数です。", w, k)
				}
			}
		}
		return ""
	case "string":
		if m, ok := spec.Get("maxLength"); ok {
			if n, isNum := asNumber(m); !isNum || n != math.Trunc(n) || n < 1 {
				return w + ".maxLength は1以上の整数です。"
			}
		}
		if _, isStr := d.(string); hasDefault && !isStr {
			return w + ".default は文字列です。"
		}
		return ""
	case "select":
		optionsV, _ := spec.Get("options")
		options, ok := optionsV.([]any)
		if !ok || len(options) == 0 {
			return w + ".options に選択肢を並べてください。"
		}
		for _, o := range options {
			v, _ := get(o, "value")
			_, isStr := v.(string)
			label, hasLabel := get(o, "label")
			if !isStr || !isText(label, hasLabel, 80) {
				return w + ".options が正しくありません。"
			}
		}
		if hasDefault && !slices.ContainsFunc(options, func(o any) bool {
			v, ok := get(o, "value")
			return ok && equal(v, d)
		}) {
			return w + ".default は options のどれかです。"
		}
		return ""
	}
	return w + ".type は boolean、number、string、select のどれかです。"
}

// themeError is what is wrong with a theme (P16) of a plugin written for the plugin API api ("" when nothing is).
func themeError(themeV any, api string) string {
	if !apiAtLeast(api, themeAPIMinor) {
		return fmt.Sprintf("theme を使うには、api を 1.%d 以上にしてください。", themeAPIMinor)
	}
	theme, ok := asObject(themeV)
	if !ok || theme.Len() == 0 {
		return "theme に、名前と値を1つ以上書いてください。"
	}
	for _, key := range theme.keys {
		if !slices.Contains(themeNames, key) {
			return fmt.Sprintf("theme に %s という名前はありません。", jsSlice(key, 40))
		}
		// One CSS value: it cannot end the declaration, or the rule, it is put in.
		value := theme.values[key]
		s, _ := asString(value)
		if !isText(value, true, themeValueMax) || strings.ContainsAny(s, ";{}") {
			return fmt.Sprintf("theme.%s は、; { } を含まない%d文字までの値にしてください。", key, themeValueMax)
		}
	}
	return ""
}

// ErrOldMake says that a plugin is of the old make: it has a part of the plugin API 1 (`web`, a web.js; `daemon`, a
// daemon.js), which no Gasho runs any more (4rtofl/Gasho.Epic#1702), and no component of it draws anything
// (`wasm.contributes`). It is not installed; one that is installed already is listed, and does not run (OldMakeNotRun).
var ErrOldMake = errors.New("このプラグインは古い作り（web.js・daemon.js）なので、この Gasho では使えません。")

// OldMakeNotRun is why a plugin of the old make that is installed does not run (Entry.Error).
const OldMakeNotRun = "このプラグインは古い作り（web.js・daemon.js）なので、動かせません。新しいバージョンに更新してください。"

// ofOldMake says whether the gasho-plugin.json r is of the old make (ErrOldMake).
func ofOldMake(r *Object) bool {
	if !r.Has("web") && !r.Has("daemon") {
		return false
	}
	wasm, _ := r.Get("wasm")
	contributes, _ := get(wasm, "contributes")
	places, _ := asObject(contributes)
	for _, place := range places.Keys() {
		if items, _ := places.values[place].([]any); len(items) > 0 {
			return false
		}
	}
	return true
}

// CheckManifest checks a plugin's gasho-plugin.json (raw, as Decode reads it): its fields, the plugin API it needs,
// and that the files it names are among files (paths relative to its folder). folder is the name of its folder,
// which must be its id ("" to not check it). It gives the manifest, or what is wrong with it. Its parts of the plugin
// API 1 (`web`, `daemon`) are read past, and are not in the manifest; one of the old make is given with ErrOldMake, as
// what the list shows of it (its name, version and settings).
func CheckManifest(raw any, folder string, files map[string]bool) (*Object, error) {
	r, ok := asObject(raw)
	if !ok {
		return nil, errors.New("gasho-plugin.json が JSON のオブジェクトではありません。")
	}
	idV, _ := r.Get("id")
	id, ok := asString(idV)
	if !ok || !IsID(id) {
		return nil, errors.New("id は、英小文字で始まり、英小文字・数字・- からなる2〜32文字にしてください。")
	}
	if folder != "" && folder != id {
		return nil, fmt.Errorf("フォルダーの名前（%s）と id（%s）が違います。", folder, id)
	}
	name, hasName := r.Get("name")
	if !isText(name, hasName, 40) {
		return nil, errors.New("name を40文字までで書いてください。")
	}
	versionV, _ := r.Get("version")
	version, ok := asString(versionV)
	if !ok || !IsPluginVersion(version) {
		return nil, errors.New("version は 1.2.0 の形で書いてください。")
	}
	description, hasDescription := r.Get("description")
	if d, isStr := asString(description); hasDescription && (!isStr || jsLen(d) > 300) {
		return nil, errors.New("description は300文字までです。")
	}
	// Which genres there are is up to the catalog: any id of the right form is kept.
	genre, hasGenre := r.Get("genre")
	if g, isStr := asString(genre); hasGenre && (!isStr || !IsID(g)) {
		return nil, errors.New("genre は、英小文字で始まり、英小文字・数字・- からなる2〜32文字のジャンルの ID にしてください。")
	}
	apiV, _ := r.Get("api")
	if wrong := APIProblem(apiV); wrong != "" {
		return nil, errors.New(wrong)
	}
	api, _ := asString(apiV)
	major, _, _ := apiOf(api)
	if major == WasmAPIMajor {
		for _, part := range []string{"web", "daemon"} {
			if r.Has(part) {
				return nil, fmt.Errorf("%s は、プラグインの API 1.x のものです。api を %s にするときは書けません。", part, api)
			}
		}
	}
	m := NewObject()
	m.Set("id", id)
	nameS, _ := asString(name)
	m.Set("name", jsTrim(nameS))
	m.Set("version", version)
	m.Set("api", api)
	if d, _ := asString(description); jsTrim(d) != "" {
		m.Set("description", jsTrim(d))
	}
	if hasGenre {
		m.Set("genre", genre)
	}
	if ofOldMake(r) {
		// Its settings, for what is kept of them to be shown; those that are not right are left out.
		if settings, err := settingsOf(r); err == nil && settings != nil {
			m.Set("settings", settings)
		}
		return m, ErrOldMake
	}
	fileOf := func(v any, what string) (string, error) {
		rel, ok := SafeRelative(v)
		if !ok {
			return "", fmt.Errorf("%s のファイルの指定が正しくありません。", what)
		}
		if !files[rel] {
			return "", fmt.Errorf("%s のファイル（%s）がありません。ビルドしましたか。", what, rel)
		}
		return rel, nil
	}
	if themeV, ok := r.Get("theme"); ok {
		if wrong := themeError(themeV, api); wrong != "" {
			return nil, errors.New(wrong)
		}
		theme, _ := asObject(themeV)
		t := NewObject()
		for _, k := range theme.keys {
			s, _ := asString(theme.values[k])
			t.Set(k, jsTrim(s))
		}
		m.Set("theme", t)
	}
	// Set last, after the keys of 1.x.
	var wasm *Object
	if wasmV, ok := r.Get("wasm"); ok {
		w, err := wasmOf(wasmV, fileOf)
		if err != nil {
			return nil, err
		}
		if built, _ := w.Get("api"); major == WasmAPIMajor && built != api {
			return nil, fmt.Errorf("api（%s）と wasm.api（%v）を同じにしてください。", api, built)
		}
		wasm = w
	}
	if !m.Has("theme") && wasm == nil {
		return nil, errors.New("theme か wasm のどちらかは要ります。")
	}
	if methodsV, ok := r.Get("methods"); ok {
		methods, ok := asObject(methodsV)
		if !ok {
			return nil, errors.New("methods が正しくありません。")
		}
		out := NewObject()
		for _, key := range methods.keys {
			spec := methods.values[key]
			if !isKey(key) {
				return nil, fmt.Errorf("methods の名前（%s）が正しくありません。", key)
			}
			kindV, _ := get(spec, "kind")
			kind, _ := asString(kindV)
			if kind != "read" && kind != "write" {
				return nil, fmt.Errorf("methods.%s.kind は read か write です。", key)
			}
			t, hasT := get(spec, "timeoutSeconds")
			n, isNum := asNumber(t)
			if hasT && (!isNum || !(n > 0 && n <= MaxTimeoutSeconds)) {
				return nil, fmt.Errorf("methods.%s.timeoutSeconds は %s までの秒数です。", key, jsNumber(MaxTimeoutSeconds))
			}
			// A whole number of seconds, at least 1: a manifest may say 1.5 or 0.5, and what goes to gasho-daemon is
			// whole.
			s := NewObject()
			s.Set("kind", kind)
			if hasT {
				s.Set("timeoutSeconds", json.Number(strconv.FormatInt(max(int64(math.Floor(n+0.5)), 1), 10)))
			}
			out.Set(key, s)
		}
		if out.Len() > 0 && !wasm.Has("daemon") && !wasm.Has("hub") {
			return nil, errors.New("methods があるのに、wasm.daemon も wasm.hub もありません。")
		}
		m.Set("methods", out)
	}
	if permsV, ok := r.Get("permissions"); ok {
		list, isList := permsV.([]any)
		if isList {
			for _, x := range list {
				if s, ok := asString(x); !ok || !slices.Contains(permissions, s) {
					isList = false
					break
				}
			}
		}
		if !isList {
			return nil, errors.New("permissions に使えるのは session.input、session.launch、session.remove、worktree.remove、session.notification、terminal です。")
		}
		if slices.Contains(list, any("terminal")) {
			if !apiAtLeast(api, terminalAPIMinor) {
				return nil, fmt.Errorf("permissions の terminal を使うには、api を 1.%d 以上にしてください。", terminalAPIMinor)
			}
		}
		seen := []any{}
		for _, p := range list {
			if !slices.Contains(seen, p) {
				seen = append(seen, p)
			}
		}
		m.Set("permissions", seen)
	}
	settings, err := settingsOf(r)
	if err != nil {
		return nil, err
	}
	if settings != nil {
		m.Set("settings", settings)
	}
	if wasm != nil {
		ws, _ := wasm.Get("settings")
		top, _ := m.Get("settings")
		for _, key := range keysOf(ws) {
			if _, ok := get(top, key); ok {
				return nil, fmt.Errorf("wasm.settings の %s は settings にもあります。設定の名前は重ねないでください。", key)
			}
		}
		m.Set("wasm", wasm)
	}
	return m, nil
}

// settingsOf is the settings of gasho-plugin.json, checked: nil when it has none.
func settingsOf(r *Object) (*Object, error) {
	v, ok := r.Get("settings")
	if !ok {
		return nil, nil
	}
	settings, ok := asObject(v)
	if !ok {
		return nil, errors.New("settings が正しくありません。")
	}
	for _, key := range settings.keys {
		if !isKey(key) {
			return nil, fmt.Errorf("settings の名前（%s）が正しくありません。", key)
		}
		if wrong := settingError("settings", key, settings.values[key], "browser", "server"); wrong != "" {
			return nil, errors.New(wrong)
		}
	}
	return settings, nil
}

// keysOf is the keys of a value of a manifest that is an object (none for another).
func keysOf(v any) []string {
	o, ok := asObject(v)
	if !ok {
		return nil
	}
	return o.Keys()
}

// SettingValue is the value a setting has: value when it fits the spec, otherwise its default (false when there is
// neither).
func SettingValue(spec any, value any, present bool) (any, bool) {
	if SettingProblem(spec, value, present) == "" {
		return value, present
	}
	return get(spec, "default")
}

// SettingProblem is why value does not fit a setting ("" when it does). present is false for no value at all.
func SettingProblem(spec any, value any, present bool) string {
	n := func(k string) (float64, bool) {
		v, _ := get(spec, k)
		return asNumber(v)
	}
	typ, _ := get(spec, "type")
	t, _ := asString(typ)
	switch t {
	case "boolean":
		if _, ok := value.(bool); !present || !ok {
			return "true か false を選んでください。"
		}
	case "number":
		v, ok := asNumber(value)
		if !present || !ok {
			return "数を入れてください。"
		}
		if m, ok := n("min"); ok && v < m {
			return jsNumber(m) + " 以上にしてください。"
		}
		if m, ok := n("max"); ok && v > m {
			return jsNumber(m) + " 以下にしてください。"
		}
	case "string":
		v, ok := asString(value)
		if !present || !ok {
			return "文字を入れてください。"
		}
		m, ok := n("maxLength")
		if !ok {
			m = 10_000
		}
		if float64(jsLen(v)) > m {
			return jsNumber(m) + "文字までです。"
		}
	case "select":
		optionsV, _ := get(spec, "options")
		options, _ := optionsV.([]any)
		if !present || !slices.ContainsFunc(options, func(o any) bool {
			v, ok := get(o, "value")
			return ok && equal(v, value)
		}) {
			return "選択肢から選んでください。"
		}
	}
	return ""
}

// HasPermission is whether a manifest (as CheckManifest made it) asks for the permission p.
func HasPermission(m *Object, p string) bool {
	if m == nil {
		return false
	}
	list, _ := m.Get("permissions")
	l, _ := list.([]any)
	return slices.Contains(l, any(p))
}

// Permissions is all that a manifest (as CheckManifest made it) asks for: its permissions, then those of wasm.permissions.
func Permissions(m *Object) []any {
	list, _ := m.Get("permissions")
	l, _ := list.([]any)
	all := slices.Clone(l)
	w, _ := m.Get("wasm")
	more, _ := get(w, "permissions")
	l, _ = more.([]any)
	for _, p := range l {
		if !slices.Contains(all, p) {
			all = append(all, p)
		}
	}
	return all
}

// WasmAPIProblem is why this Gasho server cannot take the parts of a plugin built for the plugin API 2 api ("" when it
// can).
func WasmAPIProblem(api any) string {
	s, _ := asString(api)
	major, minor, ok := apiOf(s)
	if !ok || major < WasmAPIMajor {
		return "wasm.api は 2.0 の形で書いてください。"
	}
	if major != WasmAPIMajor || minor > WasmAPIMinor {
		return fmt.Sprintf("このプラグインの wasm の部分はプラグインの API %s が要りますが、この Gasho は %s までです。", s, WasmAPI)
	}
	return ""
}

// isCommand is a command's name, to be found on the working server's PATH: not a path, nor a line of words.
func isCommand(s string) bool {
	if s == "" || len(s) > 64 || s == "." || s == ".." {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '_' || c == '+' || c == '-') {
			return false
		}
	}
	return s[0] != '-'
}

// isContributionID is the id of a view in its place (PluginContribution `id`): 1-64 of a-z, 0-9 and "-".
func isContributionID(s string) bool {
	if s == "" || len(s) > 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// wasmOf checks gasho-plugin.json `wasm` (PluginWasmSpec of the protocol): the plugin API 2 its components are built
// for, the files of its components (fileOf), its permissions of plugin API 2 (process, and those of 2.1), the commands
// process may run, and what it contributes. What it contributes is kept as it was written, once each list is of items with ids of their
// own, drawn by parts it has.
func wasmOf(v any, fileOf func(v any, what string) (string, error)) (*Object, error) {
	spec, ok := asObject(v)
	if !ok {
		return nil, errors.New("wasm が正しくありません。")
	}
	apiV, _ := spec.Get("api")
	if wrong := WasmAPIProblem(apiV); wrong != "" {
		return nil, errors.New(wrong)
	}
	api, _ := asString(apiV)
	w := NewObject()
	w.Set("api", api)
	for _, part := range WasmParts {
		file, ok := spec.Get(part)
		if !ok {
			continue
		}
		rel, err := fileOf(file, part+".wasm")
		if err != nil {
			return nil, err
		}
		w.Set(part, rel)
	}
	if !w.Has("daemon") && !w.Has("hub") && !w.Has("app") {
		return nil, errors.New("wasm に daemon・hub・app のどれかの component を書いてください。")
	}
	process := false
	if permsV, ok := spec.Get("permissions"); ok {
		allowed := wasmPermissions
		_, minor, _ := apiOf(api)
		if minor >= 1 {
			allowed = slices.Concat(wasmPermissions, wasmPermissions21)
		}
		list, isList := permsV.([]any)
		kept := []any{}
		for _, p := range list {
			s, ok := asString(p)
			if ok && minor < 1 && slices.Contains(wasmPermissions21, s) {
				return nil, fmt.Errorf("wasm.permissions の %s は、プラグインの API 2.1 からの権限です。wasm.api を 2.1 以上にしてください。", s)
			}
			if !ok || !slices.Contains(allowed, s) {
				isList = false
				break
			}
			if !slices.Contains(kept, p) {
				kept = append(kept, p)
			}
		}
		if !isList {
			return nil, fmt.Errorf("wasm.permissions に使えるのは %s だけです（ほかの権限は permissions に書きます）。", strings.Join(allowed, "・"))
		}
		process = slices.Contains(kept, any("process"))
		w.Set("permissions", kept)
	}
	if commandsV, ok := spec.Get("commands"); ok {
		if !process {
			return nil, errors.New("commands は、wasm.permissions に process があるときだけ書けます。")
		}
		list, isList := commandsV.([]any)
		if !isList || len(list) > maxCommands {
			return nil, fmt.Errorf("wasm.commands は、%d個までのコマンドの名前の並びにしてください。", maxCommands)
		}
		kept := []any{}
		for _, c := range list {
			s, ok := asString(c)
			if !ok || !isCommand(s) {
				return nil, fmt.Errorf("wasm.commands のコマンド（%s）は、パスや引数を付けない名前にしてください。", jsSlice(fmt.Sprint(c), 40))
			}
			if !slices.Contains(kept, c) {
				kept = append(kept, c)
			}
		}
		w.Set("commands", kept)
	}
	if contributesV, ok := spec.Get("contributes"); ok {
		if err := contributesError(contributesV, w); err != nil {
			return nil, err
		}
		w.Set("contributes", contributesV)
	}
	// The settings of the hub part (scope hub: one value on the Gasho server), apart from settings, which a Gasho server
	// that knows no wasm checks and would refuse the scope hub in (4rtofl/Gasho.Hub#335).
	if settingsV, ok := spec.Get("settings"); ok {
		settings, ok := asObject(settingsV)
		if !ok {
			return nil, errors.New("wasm.settings が正しくありません。")
		}
		if !w.Has("hub") && settings.Len() > 0 {
			return nil, errors.New("wasm.settings は、wasm に hub があるときだけ書けます（hub の part が読む設定です）。")
		}
		for _, key := range settings.keys {
			if !isKey(key) {
				return nil, fmt.Errorf("wasm.settings の名前（%s）が正しくありません。", key)
			}
			if wrong := settingError("wasm.settings", key, settings.values[key], "hub"); wrong != "" {
				return nil, errors.New(wrong)
			}
		}
		w.Set("settings", settings)
	}
	return w, nil
}

// HasHubPart says whether a manifest (as CheckManifest made it) has a part that runs on the Gasho server: a hub.wasm.
func HasHubPart(m *Object) bool { return WasmFile(m, "hub") != "" }

// HubSettings is the settings of a manifest (as CheckManifest made it) that its hub part reads (wasm.settings, of the
// scope hub): an empty object when it has none.
func HubSettings(m *Object) *Object {
	if m == nil {
		return NewObject()
	}
	w, _ := m.Get("wasm")
	s, _ := get(w, "settings")
	if o, ok := asObject(s); ok {
		return o
	}
	return NewObject()
}

// SettingSpec is the setting key of a manifest (as CheckManifest made it): of settings (scope browser or server), or
// of wasm.settings (scope hub).
func SettingSpec(m *Object, key string) (any, bool) {
	if m == nil {
		return nil, false
	}
	top, _ := m.Get("settings")
	if spec, ok := get(top, key); ok {
		return spec, true
	}
	return HubSettings(m).Get(key)
}

// ScopeOf is the scope of a setting's spec ("browser", "server", "hub").
func ScopeOf(spec any) string {
	v, _ := get(spec, "scope")
	s, _ := asString(v)
	return s
}

// contributesError is what is wrong with gasho-plugin.json `wasm.contributes` (nil when nothing is), of the parts w
// has.
func contributesError(v any, w *Object) error {
	contributes, ok := asObject(v)
	if !ok {
		return errors.New("wasm.contributes は、場所ごとの並びのオブジェクトにしてください。")
	}
	if b, err := json.Marshal(contributes); err != nil || len(b) > maxContributesBytes {
		return fmt.Errorf("wasm.contributes が大きすぎます（%dKB まで）。", maxContributesBytes/1024)
	}
	apiV, _ := w.Get("api")
	api, _ := asString(apiV)
	_, minor, _ := apiOf(api)
	newer := func(what string) error {
		return fmt.Errorf("%s は、プラグインの API 2.2 からです。wasm.api を 2.2 以上にしてください。", what)
	}
	for _, place := range contributes.keys {
		what := "wasm.contributes." + place
		if !isKey(place) {
			return fmt.Errorf("wasm.contributes の場所の名前（%s）が正しくありません。", jsSlice(place, 40))
		}
		list, ok := contributes.values[place].([]any)
		if !ok {
			return fmt.Errorf("%s は、項目の並びにしてください。", what)
		}
		if slices.Contains(contributesPlaces22, place) {
			switch {
			case minor < 2:
				return newer(what)
			case len(list) > 1:
				return fmt.Errorf("%s に書けるのは 1 つだけです。", what)
			case !w.Has("daemon"):
				return fmt.Errorf("%s を描く daemon の part がありません。", what)
			}
		}
		ids := []string{}
		for _, item := range list {
			if _, ok := asObject(item); !ok {
				return fmt.Errorf("%s の項目が正しくありません。", what)
			}
			idV, _ := get(item, "id")
			id, ok := asString(idV)
			if !ok || !isContributionID(id) {
				return fmt.Errorf("%s の id は、英小文字・数字・- からなる1〜64文字にしてください。", what)
			}
			if slices.Contains(ids, id) {
				return fmt.Errorf("%s の id（%s）が重なっています。", what, id)
			}
			ids = append(ids, id)
			for _, field := range contributesFields22[place] {
				if _, has := get(item, field); has && minor < 2 {
					return newer(fmt.Sprintf("%s の %s の %s", what, id, field))
				}
			}
			partsV, hasParts := get(item, "parts")
			if !hasParts {
				continue
			}
			parts, ok := partsV.([]any)
			if !ok || len(parts) == 0 {
				return fmt.Errorf("%s の %s の parts に、描く part（app・daemon・hub）を並べてください。", what, id)
			}
			for _, p := range parts {
				s, ok := asString(p)
				if !ok || !slices.Contains(WasmParts, s) {
					return fmt.Errorf("%s の %s の parts に使えるのは app・daemon・hub です。", what, id)
				}
				if !w.Has(s) {
					return fmt.Errorf("%s の %s を描く %s の part がありません。", what, id, s)
				}
			}
		}
	}
	return nil
}

// WasmFile is the file of the component of part (daemon, hub, app) of a manifest (as CheckManifest made it): "" when
// it has none.
func WasmFile(m *Object, part string) string {
	if m == nil {
		return ""
	}
	w, _ := m.Get("wasm")
	f, _ := get(w, part)
	s, _ := asString(f)
	return s
}

// WasmHasPermission is whether a manifest (as CheckManifest made it) asks for the permission p of plugin API 2
// (wasm.permissions).
func WasmHasPermission(m *Object, p string) bool {
	if m == nil {
		return false
	}
	w, _ := m.Get("wasm")
	list, _ := get(w, "permissions")
	l, _ := list.([]any)
	return slices.Contains(l, any(p))
}
