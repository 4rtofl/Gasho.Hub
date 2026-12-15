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
	APIMinor = 30
	API      = "1.30"
)

var permissions = []string{
	"session.input",
	"session.launch",
	"session.remove",
	"worktree.remove",
	"session.notification",
	// terminal opens the pty terminal of a session's folder in the web part (4rtofl/Gasho.Epic#84).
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

// APIProblem is why this Gasho server cannot run a plugin written for the plugin API api ("" when it can).
func APIProblem(api any) string {
	s, _ := asString(api)
	major, minor, ok := apiOf(s)
	if !ok {
		return "api は 1.0 の形で書いてください。"
	}
	if major != APIMajor || minor > APIMinor {
		return fmt.Sprintf("このプラグインはプラグインの API %s が要りますが、この Gasho は %s までです。", s, API)
	}
	return ""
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

// SafeRelative is a file of the plugin, relative to its folder ("web.js", "assets/x.js"): never one outside it.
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

func settingError(key string, specV any) string {
	w := "settings." + key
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
	if s, _ := asString(scope); s != "browser" && s != "server" {
		return w + ".scope は browser か server です。"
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
	if _, minor, ok := apiOf(api); !ok || minor < themeAPIMinor {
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

// CheckManifest checks a plugin's gasho-plugin.json (raw, as Decode reads it): its fields, the plugin API it needs,
// and that the files it names are among files (paths relative to its folder). folder is the name of its folder,
// which must be its id ("" to not check it). It gives the manifest, or what is wrong with it.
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
	if webV, ok := r.Get("web"); ok {
		web, ok := asObject(webV)
		if !ok {
			return nil, errors.New("web が正しくありません。")
		}
		w := NewObject()
		js, _ := web.Get("js")
		rel, err := fileOf(js, "web.js")
		if err != nil {
			return nil, err
		}
		w.Set("js", rel)
		if css, ok := web.Get("css"); ok {
			rel, err := fileOf(css, "web.css")
			if err != nil {
				return nil, err
			}
			w.Set("css", rel)
		}
		m.Set("web", w)
	}
	if daemonV, ok := r.Get("daemon"); ok {
		daemon, ok := asObject(daemonV)
		if !ok {
			return nil, errors.New("daemon が正しくありません。")
		}
		js, _ := daemon.Get("js")
		rel, err := fileOf(js, "daemon.js")
		if err != nil {
			return nil, err
		}
		d := NewObject()
		d.Set("js", rel)
		m.Set("daemon", d)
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
	if !m.Has("web") && !m.Has("daemon") && !m.Has("theme") {
		return nil, errors.New("web・daemon・theme のどれかは要ります。")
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
		if out.Len() > 0 && !m.Has("daemon") {
			return nil, errors.New("methods があるのに daemon がありません。")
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
			if _, minor, ok := apiOf(api); !ok || minor < terminalAPIMinor {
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
	if settingsV, ok := r.Get("settings"); ok {
		settings, ok := asObject(settingsV)
		if !ok {
			return nil, errors.New("settings が正しくありません。")
		}
		for _, key := range settings.keys {
			if !isKey(key) {
				return nil, fmt.Errorf("settings の名前（%s）が正しくありません。", key)
			}
			if wrong := settingError(key, settings.values[key]); wrong != "" {
				return nil, errors.New(wrong)
			}
		}
		m.Set("settings", settings)
	}
	return m, nil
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
