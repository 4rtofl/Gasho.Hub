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

// SetShared keeps a value a plugin shares between screens, as JSON text already checked, so that its size is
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

// Name is the name of the plugin e: its manifest's, or its id when it has none.
func (e Entry) Name() string {
	if v, ok := e.Manifest().Get("name"); ok {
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
// (DaemonPluginEntry of the protocol): the components, all the permissions and the commands (DaemonPluginWasm), and the
// plugin's shared values. wasm: the gasho-daemons run components; the others are told of none.
func DaemonEntries(ctx context.Context, entries []Entry, wasm bool) ([]any, error) {
	out := []any{}
	if !wasm {
		return out, nil
	}
	for _, e := range entries {
		if e.Revision == nil {
			continue
		}
		m := e.Revision.Manifest
		if !HasDaemonPart(m) {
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
		shared, err := Shared(ctx, e.ID)
		if err != nil {
			return nil, err
		}
		w, _ := m.Get("wasm")
		told := map[string]any{"api": WasmAPIOf(m), "components": e.Revision.Components}
		if all := Permissions(m); len(all) > 0 {
			told["permissions"] = all
		}
		if commands, ok := get(w, "commands"); ok {
			told["commands"] = commands
		}
		entry := map[string]any{"id": e.ID, "hash": e.Revision.Hash, "run": run, "settings": settings, "wasm": told, "shared": shared}
		if HasPermission(m, "session.notification") {
			entry["sessionStop"] = true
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
