// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
)

// ---- what hub.db keeps of plugins: the write side ----

// SetEnabled enables or disables a plugin. The column machines held where the daemon part ran, when that could be
// chosen; the daemon part now runs on every working server, and "all" is written for an older Gasho server that reads
// it.
func SetEnabled(ctx context.Context, id string, enabled bool) error {
	on := 0
	if enabled {
		on = 1
	}
	_, err := db.Exec(ctx, `INSERT INTO plugins (id, enabled, machines) VALUES (?, ?, '"all"')
		ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, machines = excluded.machines`, id, on)
	return err
}

func setValue(ctx context.Context, table, id, key, json string) error {
	_, err := db.Exec(ctx, "INSERT INTO "+table+" (plugin, key, value) VALUES (?, ?, ?) "+
		"ON CONFLICT(plugin, key) DO UPDATE SET value = excluded.value", id, key, json)
	return err
}

// SetSetting keeps a setting the Gasho server keeps (scope "server"), as JSON text.
func SetSetting(ctx context.Context, id, key, json string) error {
	return setValue(ctx, "plugin_settings", id, key, json)
}

// SetShared keeps a value of a plugin's web part (useSharedState), as JSON text already checked, so that its size is
// what was counted.
func SetShared(ctx context.Context, id, key, json string) error {
	return setValue(ctx, "plugin_shared", id, key, json)
}

// Forget forgets a removed plugin: its state, its settings and its shared values.
func Forget(ctx context.Context, id string) error {
	for _, q := range []string{
		"DELETE FROM plugins WHERE id = ?",
		"DELETE FROM plugin_settings WHERE plugin = ?",
		"DELETE FROM plugin_shared WHERE plugin = ?",
	} {
		if _, err := db.Exec(ctx, q, id); err != nil {
			return err
		}
	}
	return nil
}

// ManageEvent is the record of an operation on plugins (the operations log), by the browser device.
func ManageEvent(event, summary, device string) map[string]any {
	return map[string]any{"machine": "", "sessionId": "", "event": event, "at": auth.NowMs(), "summary": summary + " (by " + device + ")"}
}

// name is a plugin's name in its manifest ("" when it has none).
func name(m *Object) string {
	v, _ := m.Get("name")
	s, _ := asString(v)
	return s
}

// Name is the name of the plugin e: its manifest's, or its id when no version of it passed the checks.
func (e Entry) Name() string {
	if e.Revision == nil {
		return e.ID
	}
	if v, ok := e.Revision.Manifest.Get("name"); ok {
		if s, ok := asString(v); ok {
			return s
		}
	}
	return e.ID
}

// DisableOtherThemes keeps one theme (P16) enabled at a time: enabling or adding one (id, named name) disables the
// others enabled among entries. The operations to record.
func DisableOtherThemes(ctx context.Context, entries []Entry, id, themeName, device string) ([]map[string]any, error) {
	var events []map[string]any
	for _, e := range entries {
		if e.Revision == nil || e.ID == id || !e.Revision.Manifest.Has("theme") {
			continue
		}
		enabled, err := Enabled(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		if !enabled {
			continue
		}
		if err := SetEnabled(ctx, e.ID, false); err != nil {
			return nil, err
		}
		events = append(events, ManageEvent("Gasho:plugin.enable", name(e.Revision.Manifest)+" [off]（"+themeName+" に切り替え）", device))
	}
	return events, nil
}

// DaemonEntries is the plugins with a daemon part among entries, as gasho-daemons are told to run them
// (DaemonPluginEntry of the protocol). wasm: the Beta feature wasm-plugins is enabled for the gasho-daemons, which are
// told then the parts of plugin API 2 too (DaemonPluginWasm: the components, all the permissions, the commands) and the
// plugin's shared values; and of a plugin of the 2.x part alone. Otherwise each is as for a plugin of 1.x alone.
func DaemonEntries(ctx context.Context, entries []Entry, wasm bool) ([]any, error) {
	out := []any{}
	for _, e := range entries {
		if e.Revision == nil {
			continue
		}
		m := e.Revision.Manifest
		component := wasm && WasmFile(m, "daemon") != ""
		if !m.Has("daemon") && !component {
			continue
		}
		run, err := Enabled(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		settings, err := ServerValues(ctx, e.ID, m)
		if err != nil {
			return nil, err
		}
		entry := map[string]any{"id": e.ID, "hash": e.Revision.Hash, "run": run, "settings": settings}
		var perms []any
		if permissions, ok := m.Get("permissions"); ok {
			if list, ok := permissions.([]any); ok {
				perms = list
				for _, p := range list {
					if p == "session.notification" {
						entry["sessionStop"] = true
					}
				}
			}
		}
		if component {
			w, _ := m.Get("wasm")
			api, _ := get(w, "api")
			told := map[string]any{"api": api, "components": e.Revision.Components}
			all := slices.Clone(perms)
			if more, ok := get(w, "permissions"); ok {
				for _, p := range more.([]any) {
					if !slices.Contains(all, p) {
						all = append(all, p)
					}
				}
			}
			if len(all) > 0 {
				told["permissions"] = all
			}
			if commands, ok := get(w, "commands"); ok {
				told["commands"] = commands
			}
			entry["wasm"] = told
			shared, err := Shared(ctx, e.ID)
			if err != nil {
				return nil, err
			}
			entry["shared"] = shared
		}
		out = append(out, entry)
	}
	return out, nil
}

// ---- the plugins folder ----

func randomHex() string {
	b := make([]byte, 4)
	_, _ = rand.Read(b)
	return hex.EncodeToString(b)
}

// SwapPluginFolder puts a plugin's folder made aside (made, inside the plugins folder) in place of the plugin id, so
// that the Gasho server never reads a half-written plugin: the old folder (or link) is moved away first and removed
// after.
func SwapPluginFolder(pluginsDir, id, made string) error {
	target := filepath.Join(pluginsDir, id)
	old := filepath.Join(pluginsDir, "."+id+"-old-"+randomHex())
	_, err := os.Lstat(target)
	had := err == nil
	if had {
		if err := os.Rename(target, old); err != nil {
			return err
		}
	}
	if err := os.Rename(made, target); err != nil {
		if had {
			_ = os.Rename(old, target)
		}
		return err
	}
	if had {
		// A folder, or a link (os.RemoveAll removes the link, not what it points at).
		_ = os.RemoveAll(old)
	}
	return nil
}

// RemovePluginFolder removes a plugin's folder, or only the link for one being developed; false when there is none.
func RemovePluginFolder(pluginsDir, id string) (bool, error) {
	if id == "" || strings.ContainsAny(id, "/\\") || strings.HasPrefix(id, ".") {
		return false, nil
	}
	target := filepath.Join(pluginsDir, id)
	st, err := os.Lstat(target)
	if err != nil {
		return false, nil
	}
	if st.Mode()&fs.ModeSymlink != 0 || st.Mode().IsRegular() {
		return true, os.Remove(target)
	}
	return true, os.RemoveAll(target)
}
