// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"context"
	"encoding/json"
	"slices"
	"strings"

	"go.laravel.com/db"
)

// ---- what hub.db keeps of plugins ----

// Enabled says whether a plugin is enabled: one never changed is.
func Enabled(ctx context.Context, id string) (bool, error) {
	rows, err := db.Select[int64](ctx, "SELECT enabled FROM plugins WHERE id = ?", id)
	if err != nil || len(rows) == 0 {
		return true, err
	}
	return rows[0] == 1, nil
}

// values is the values of a plugin kept in table (plugin_settings or plugin_shared), as saved: one that cannot be
// read is left out.
func values(ctx context.Context, table, id string) (*Object, error) {
	rows, err := db.Select[struct {
		Key   string `db:"key"`
		Value string `db:"value"`
	}](ctx, "SELECT key, value FROM "+table+" WHERE plugin = ?", id)
	if err != nil {
		return nil, err
	}
	out := NewObject()
	for _, r := range rows {
		if v, err := Decode([]byte(r.Value)); err == nil {
			out.Set(r.Key, v)
		}
	}
	return out, nil
}

// Settings is the settings of a plugin that the Gasho server keeps (scope "server" and "hub"), as saved.
func Settings(ctx context.Context, id string) (*Object, error) {
	return values(ctx, "plugin_settings", id)
}

// Shared is the JSON values a plugin's web part keeps for every browser (useSharedState), as saved.
func Shared(ctx context.Context, id string) (*Object, error) { return values(ctx, "plugin_shared", id) }

// Values is the values of the settings the Gasho server keeps (scope "server", and "hub" in wasm.settings) of a plugin
// with manifest, with the defaults of those not set: PluginInfo.values.
func Values(ctx context.Context, id string, manifest *Object) (*Object, error) {
	return kept(ctx, id, manifest, "server", "hub")
}

// ServerValues is the values of the settings of scope "server" of a plugin with manifest, with the defaults of those not
// set: what gasho-daemons are told (DaemonEntries). Those of scope "hub" are the hub part's alone.
func ServerValues(ctx context.Context, id string, manifest *Object) (*Object, error) {
	return kept(ctx, id, manifest, "server")
}

// HubValues is the values of the settings of a plugin's hub part (scope "hub", wasm.settings), with the defaults of
// those not set: hub-host.settings.
func HubValues(ctx context.Context, id string, manifest *Object) (*Object, error) {
	return kept(ctx, id, manifest, "hub")
}

// kept is the values of the settings of scopes of a plugin with manifest, with the defaults of those not set.
func kept(ctx context.Context, id string, manifest *Object, scopes ...string) (*Object, error) {
	saved, err := Settings(ctx, id)
	if err != nil {
		return nil, err
	}
	out := NewObject()
	settingsV, _ := manifest.Get("settings")
	settings, _ := asObject(settingsV)
	hub := HubSettings(manifest)
	for _, list := range []*Object{settings, hub} {
		for _, key := range list.Keys() {
			spec := list.values[key]
			if !slices.Contains(scopes, ScopeOf(spec)) {
				continue
			}
			value, present := saved.Get(key)
			if v, ok := SettingValue(spec, value, present); ok {
				out.Set(key, v)
			}
		}
	}
	return out, nil
}

// ---- the relay's part ----

// apiPrefix is `/^(\d+)\.(\d+)/`.
func apiPrefix(api string) (int64, int64, bool) {
	digits := func(s string) int {
		n := 0
		for n < len(s) && s[n] >= '0' && s[n] <= '9' {
			n++
		}
		return n
	}
	a := digits(api)
	rest, ok := strings.CutPrefix(api[a:], ".")
	if !ok {
		return 0, 0, false
	}
	b := digits(rest)
	if a == 0 || b == 0 {
		return 0, 0, false
	}
	return parseOr(api[:a]), parseOr(rest[:b]), true
}

// HasDaemonPart says whether a manifest (as CheckManifest made it) has a part that runs on the working servers: a
// daemon.js (1.x), or a daemon.wasm (2.x).
func HasDaemonPart(m *Object) bool { return m.Has("daemon") || WasmFile(m, "daemon") != "" }

// wasmOnly says whether the daemon part of a manifest (as CheckManifest made it) is a component alone (2.x), with no
// daemon.js.
func wasmOnly(m *Object) bool { return !m.Has("daemon") && WasmFile(m, "daemon") != "" }

// wasmAPIOf is the plugin API 2 the components of a manifest (as CheckManifest made it) are built for: "" for none.
func wasmAPIOf(m *Object) string {
	w, _ := m.Get("wasm")
	api, _ := get(w, "api")
	s, _ := asString(api)
	return s
}

// WasmSupports says whether a gasho-daemon that runs components of the plugin API 2 api ("" for none) runs those built
// for wants: the same major, a minor up to its.
func WasmSupports(api, wants string) bool {
	major, minor, ok := apiPrefix(api)
	if !ok {
		return false
	}
	wantsMajor, wantsMinor, ok := apiPrefix(wants)
	return ok && major == WasmAPIMajor && wantsMajor == major && minor >= wantsMinor
}

// Supports says whether a gasho-daemon (its plugin API api) runs a plugin written for wants: the same major as this
// Gasho server, and a minor up to the daemon's (a 1.1 plugin may use what a 1.0 gasho-daemon does not give its
// daemon part).
func Supports(api, wants string) bool {
	major, minor, ok := apiPrefix(api)
	if !ok {
		return false
	}
	wantsMajor, wantsMinor, ok := apiPrefix(wants)
	return ok && major == APIMajor && wantsMajor == major && minor >= wantsMinor
}

// FileURL is the URL a browser loads a file of a version of a plugin from.
func FileURL(id, hash, file string) string {
	parts := strings.Split(file, "/")
	for i, p := range parts {
		parts[i] = encodeURIComponent(p)
	}
	return "/plugins/" + encodeURIComponent(id) + "/" + hash + "/" + strings.Join(parts, "/")
}

// PluginStatus is how a gasho-daemon says one of its plugins stands.
type PluginStatus struct {
	ID    string `json:"id"`
	State string `json:"state"`
	Hash  string `json:"hash,omitempty"`
	Error string `json:"error,omitempty"`
	// SHA256 is the SHA-256 of the component that runs (plugin API 2): "" while daemon.js does.
	SHA256 string `json:"sha256,omitempty"`
}

// DaemonStatus is what a connected gasho-daemon said about the plugins it runs (plugin.status).
type DaemonStatus struct {
	API string
	// WasmAPI is the plugin API 2 whose components it runs ("2.1"): "" while the Beta feature wasm-plugins is off for
	// it, and from an older one.
	WasmAPI string
	Plugins map[string]PluginStatus
}

// ParseStatus reads a gasho-daemon's plugin.status; false when it is not one.
func ParseStatus(msg json.RawMessage) (DaemonStatus, bool) {
	v, err := Decode(msg)
	if err != nil {
		return DaemonStatus{}, false
	}
	apiV, _ := get(v, "api")
	api, ok := asString(apiV)
	listV, _ := get(v, "plugins")
	list, isList := listV.([]any)
	if !ok || !isList {
		return DaemonStatus{}, false
	}
	status := DaemonStatus{API: jsSlice(api, 20), Plugins: map[string]PluginStatus{}}
	if w, ok := get(v, "wasmApi"); ok {
		if w, ok := asString(w); ok {
			status.WasmAPI = jsSlice(w, 20)
		}
	}
	for i, p := range list {
		if i == 200 {
			break
		}
		idV, _ := get(p, "id")
		id, ok := asString(idV)
		if !ok {
			continue
		}
		stateV, _ := get(p, "state")
		state, _ := asString(stateV)
		switch state {
		case "running", "stopped", "off", "failed":
		default:
			continue
		}
		s := PluginStatus{ID: id, State: state}
		if h, ok := get(p, "hash"); ok {
			if h, ok := asString(h); ok {
				s.Hash = jsSlice(h, 64)
			}
		}
		if e, ok := get(p, "error"); ok {
			if e, ok := asString(e); ok {
				s.Error = jsSlice(e, 500)
			}
		}
		if h, ok := get(p, "sha256"); ok {
			if h, ok := asString(h); ok && isSHA256(h) {
				s.SHA256 = h
			}
		}
		status.Plugins[id] = s
	}
	return status, true
}

// Runs says whether the gasho-daemon that said s runs a plugin whose gasho-plugin.json says api: of the plugin API 1 by
// its own of 1 (Supports), of 2 by the one it runs components of (WasmSupports).
func (s DaemonStatus) Runs(api string) bool {
	if major, _, ok := apiPrefix(api); ok && major == WasmAPIMajor {
		return WasmSupports(s.WasmAPI, api)
	}
	return Supports(s.API, api)
}

// DaemonState is how a plugin's daemon part stands on a working server, as browsers see it.
type DaemonState struct {
	State string `json:"state"`
	Error string `json:"error,omitempty"`
	// Wasm: what runs there is its component (plugin API 2), whose views the screen draws from their trees.
	Wasm bool `json:"wasm,omitempty"`
}

// DaemonStateOf is how the daemon part of e stands on a working server: connected says whether the working server
// is connected (with a gasho-daemon the relay knows), status is what its gasho-daemon said (nil when it said
// nothing). A gasho-daemon that runs components, but none of the plugin API 2 e is built for, is old for a plugin with
// no daemon.js to run in its place.
func DaemonStateOf(e Entry, enabled, connected bool, status *DaemonStatus) DaemonState {
	if !connected {
		return DaemonState{State: "offline"}
	}
	wants := API
	if e.Revision != nil {
		if api, ok := e.Revision.Manifest.Get("api"); ok {
			if s, ok := asString(api); ok {
				wants = s
			}
		}
	}
	if status == nil || !status.Runs(wants) {
		return DaemonState{State: "old"}
	}
	if e.Revision != nil && status.WasmAPI != "" && wasmOnly(e.Revision.Manifest) && !WasmSupports(status.WasmAPI, wasmAPIOf(e.Revision.Manifest)) {
		return DaemonState{State: "old"}
	}
	if !enabled {
		return DaemonState{State: "off"}
	}
	own, ok := status.Plugins[e.ID]
	if !ok {
		return DaemonState{State: "stopped"}
	}
	return DaemonState{State: own.State, Error: own.Error, Wasm: own.SHA256 != ""}
}

// DaemonStates is how the daemon part of e stands on each working server, by its id: the relay's to say, as it knows
// the working servers (DaemonStateOf for each).
type DaemonStates func(e Entry, enabled bool) map[string]DaemonState

// HubStates says how the hub part of e stands on the Gasho server (gasho-plugin-host): nil when it does not run there
// (the plugin is disabled or has no hub.wasm, or the Gasho server runs no gasho-plugin-host).
type HubStates func(e Entry, enabled bool) *DaemonState

// WebURLs is where a browser loads a plugin's web part from.
type WebURLs struct {
	JS  string `json:"js,omitempty"`
	CSS string `json:"css,omitempty"`
}

// Info is an installed plugin as browsers see it (PluginInfo of the protocol).
type Info struct {
	ID       string   `json:"id"`
	Manifest *Object  `json:"manifest"`
	Dev      bool     `json:"dev"`
	Enabled  bool     `json:"enabled"`
	Values   *Object  `json:"values"`
	Shared   *Object  `json:"shared"`
	Hash     string   `json:"hash,omitempty"`
	Web      *WebURLs `json:"web,omitempty"`
	Error    string   `json:"error,omitempty"`
	// Components are its components of plugin API 2, for an app that runs a part itself (Gasho.GPUI, the app part).
	Components []Component `json:"components,omitempty"`
	// Daemon is there for a plugin with a daemon part, of 1.x or 2.x (an empty object with no working server).
	Daemon map[string]DaemonState `json:"-"`
	// Hub is how its hub part (plugin API 2) stands in gasho-plugin-host, while the Gasho server runs it.
	Hub *DaemonState `json:"hub,omitempty"`
}

// MarshalJSON writes daemon as an object (empty too) for a plugin with a daemon part, and leaves it out for others.
func (i Info) MarshalJSON() ([]byte, error) {
	type plain Info
	var daemon *map[string]DaemonState
	if i.Daemon != nil {
		daemon = &i.Daemon
	}
	return json.Marshal(struct {
		plain
		Daemon *map[string]DaemonState `json:"daemon,omitempty"`
	}{plain(i), daemon})
}

// InfoOf is the plugin e as browsers see it; daemon says how its daemon part stands (nil: no working server), hub how
// its hub part does (nil: none runs).
func InfoOf(ctx context.Context, e Entry, daemon DaemonStates, hub HubStates) (Info, error) {
	manifest := NewObject()
	if e.Revision != nil {
		manifest = e.Revision.Manifest
	} else {
		manifest.Set("id", e.ID)
		manifest.Set("name", e.ID)
		manifest.Set("version", "")
		manifest.Set("api", "")
	}
	enabled, err := Enabled(ctx, e.ID)
	if err != nil {
		return Info{}, err
	}
	info := Info{ID: e.ID, Manifest: manifest, Dev: e.Dev, Enabled: enabled, Values: NewObject(), Error: e.Error}
	if e.Revision != nil {
		if info.Values, err = Values(ctx, e.ID, manifest); err != nil {
			return Info{}, err
		}
	}
	if info.Shared, err = Shared(ctx, e.ID); err != nil {
		return Info{}, err
	}
	if e.Revision != nil {
		info.Hash = e.Revision.Hash
		if web, ok := manifest.Get("web"); ok {
			url := func(k string) string {
				v, _ := get(web, k)
				if f, ok := asString(v); ok {
					return FileURL(e.ID, e.Revision.Hash, f)
				}
				return ""
			}
			info.Web = &WebURLs{JS: url("js"), CSS: url("css")}
		}
		info.Components = e.Revision.Components
	}
	if hub != nil && e.Revision != nil {
		info.Hub = hub(e, enabled)
	}
	if HasDaemonPart(manifest) {
		info.Daemon = map[string]DaemonState{}
		if daemon != nil {
			for id, s := range daemon(e, enabled) {
				info.Daemon[id] = s
			}
		}
	}
	return info, nil
}

// Infos is the installed plugins as browsers see them, in JSON: snapshot.plugins (and plugin.list).
func Infos(ctx context.Context, entries []Entry, daemon DaemonStates, hub HubStates) (json.RawMessage, error) {
	out := make([]Info, 0, len(entries))
	for _, e := range entries {
		info, err := InfoOf(ctx, e, daemon, hub)
		if err != nil {
			return nil, err
		}
		out = append(out, info)
	}
	return json.Marshal(out)
}

// ---- the events of daemon parts ----

// MaxRetained is the kept events (retain) of a plugin on one working server, at most: the oldest go first.
const MaxRetained = 32

type retained struct {
	event json.RawMessage
	hash  string
}

// Retained is the kept events of daemon parts (retain), by "<plugin>\x00<machine>\x00<topic>", in the order they
// were kept, with the version of the plugin that sent each. The relay keeps them (Put when a daemon part asks, Delete
// when its plugin is removed, disabled or replaced).
type Retained struct {
	keys   []string
	events map[string]retained
}

// Put keeps event, the newest of topic of the plugin on the working server machine, sent by the version hash of the
// plugin: last, in place of the one kept before. Of the plugin on that working server, the oldest beyond MaxRetained
// are dropped.
func (r *Retained) Put(plugin, machine, topic string, event json.RawMessage, hash string) {
	if r.events == nil {
		r.events = map[string]retained{}
	}
	key := plugin + "\x00" + machine + "\x00" + topic
	r.keys = slices.DeleteFunc(r.keys, func(k string) bool { return k == key })
	r.keys = append(r.keys, key)
	r.events[key] = retained{event, hash}
	prefix := plugin + "\x00" + machine + "\x00"
	own := 0
	for _, k := range r.keys {
		if strings.HasPrefix(k, prefix) {
			own++
		}
	}
	drop := own - MaxRetained
	r.Delete(func(k, _ string) bool {
		if drop > 0 && strings.HasPrefix(k, prefix) {
			drop--
			return true
		}
		return false
	})
}

// Delete forgets the kept events for which drop says so (given each key and the version that sent it), in their
// order.
func (r *Retained) Delete(drop func(key, hash string) bool) {
	keys := r.keys[:0]
	for _, k := range r.keys {
		if drop(k, r.events[k].hash) {
			delete(r.events, k)
			continue
		}
		keys = append(keys, k)
	}
	r.keys = keys
}

// Events is the kept events, in JSON: snapshot.pluginEvents (an empty list when there are none).
func (r *Retained) Events() json.RawMessage {
	out := make([]json.RawMessage, 0, len(r.keys))
	for _, k := range r.keys {
		out = append(out, r.events[k].event)
	}
	b, _ := json.Marshal(out)
	return b
}
