// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"

	"github.com/4rtofl/Gasho.Hub/go/internal/catalog"
	"github.com/4rtofl/Gasho.Hub/go/internal/tgz"
)

// InstallRelease puts a plugin's release (tgz, the file of entry in the catalog) in the plugins folder, in place of
// the one there (made aside, then swapped), once its files pass the checks and are what the catalog says: its
// manifest (install_release of the Rust gasho-hub). The error is said for the plugins screen.
func InstallRelease(pluginsDir string, entry catalog.Entry, data []byte) (*Object, error) {
	archive, err := tgz.Read(data, tgz.Limits{MaxBytes: MaxBytes, MaxFiles: MaxFiles})
	if err != nil {
		return nil, err
	}
	if err := os.MkdirAll(pluginsDir, 0o755); err != nil {
		return nil, err
	}
	// Made inside the plugins folder (on the same disk, for the swap); the registry leaves out names starting with ".".
	made := filepath.Join(pluginsDir, "."+entry.ID+"-new-"+randomHex())
	manifest, err := func() (*Object, error) {
		if err := os.Mkdir(made, 0o755); err != nil {
			return nil, err
		}
		for _, d := range archive.Dirs {
			if err := os.MkdirAll(filepath.Join(made, filepath.FromSlash(d)), 0o755); err != nil {
				return nil, err
			}
		}
		for _, f := range archive.Files {
			to := filepath.Join(made, filepath.FromSlash(f.Path))
			if err := os.MkdirAll(filepath.Dir(to), 0o755); err != nil {
				return nil, err
			}
			if err := os.WriteFile(to, f.Data, 0o644); err != nil {
				return nil, err
			}
			_ = os.Chmod(to, 0o644)
		}
		read, err := ReadPluginFolder(made, "")
		if err != nil {
			return nil, err
		}
		m := func(k string) string {
			v, _ := read.Manifest.Get(k)
			s, _ := asString(v)
			return s
		}
		if m("id") != entry.ID {
			return nil, fmt.Errorf("中身の id（%s）がカタログ（%s）と違います。", m("id"), entry.ID)
		}
		if m("version") != entry.Version {
			return nil, fmt.Errorf("中身の版（%s）がカタログ（%s）と違います。", m("version"), entry.Version)
		}
		if err := SwapPluginFolder(pluginsDir, entry.ID, made); err != nil {
			return nil, err
		}
		return read.Manifest, nil
	}()
	if err != nil {
		_ = os.RemoveAll(made)
		return nil, err
	}
	return manifest, nil
}

// Manager adds plugins from the catalog, updates them to the catalog's version, and removes them, for browsers
// (plugin.install, plugin.update, plugin.remove; Manager of the Rust gasho-hub's hub_plugins.rs). Each takes a while
// (the download): the relay runs it in a goroutine of its own, and hears of what it records through audit. The
// registry is read again before it returns, so that what changed is known before the answer goes.
type Manager struct {
	Registry *Registry
	Catalog  *catalog.Source
}

// Audit records an operation (the operations log) and shows it to browsers.
type Audit func(event map[string]any)

// Manage does kind (plugin.install, plugin.update or plugin.remove) to the plugin id for the browser device. The
// error is the answer to give the browser.
func (m *Manager) Manage(ctx context.Context, kind, id, device string, audit Audit) error {
	switch kind {
	case "plugin.install":
		return m.install(ctx, id, device, audit)
	case "plugin.update":
		return m.update(ctx, id, device, audit)
	default:
		return m.remove(ctx, id, device, audit)
	}
}

const notInCatalog = "カタログにこのプラグインはありません。一覧を読み直してください。"

func (m *Manager) install(ctx context.Context, id, device string, audit Audit) error {
	entry, ok := m.Catalog.Find(id)
	if !ok {
		return errors.New(notInCatalog)
	}
	_, installed := m.Registry.Get(id)
	if _, err := os.Lstat(filepath.Join(m.Registry.Dir, id)); installed || err == nil {
		return fmt.Errorf("%s はすでに入っています。", entry.Name)
	}
	if wrong := APIProblem(entry.API); wrong != "" {
		return errors.New(wrong)
	}
	data, err := m.Catalog.Fetch(ctx, entry)
	if err != nil {
		return err
	}
	// Before the files, so that it is enabled from the start even when a state of it was left behind.
	if err := SetEnabled(ctx, id, true); err != nil {
		return err
	}
	manifest, err := InstallRelease(m.Registry.Dir, entry, data)
	if err != nil {
		_ = Forget(ctx, id)
		return err
	}
	audit(ManageEvent("Gasho:plugin.install", entry.Name+" "+entry.Version, device))
	// Before the scan, so that browsers never hear of two themes enabled.
	if manifest.Has("theme") {
		events, err := DisableOtherThemes(ctx, m.Registry.Entries(), id, name(manifest), device)
		if err != nil {
			return err
		}
		for _, e := range events {
			audit(e)
		}
	}
	m.Registry.Scan()
	return nil
}

func (m *Manager) update(ctx context.Context, id, device string, audit Audit) error {
	installed, ok := m.Registry.Get(id)
	if !ok {
		return errors.New("このプラグインは入っていません。")
	}
	if installed.Dev {
		return errors.New("開発中のプラグイン（リンクしたもの）は、カタログから更新しません。")
	}
	entry, ok := m.Catalog.Find(id)
	if !ok {
		return errors.New(notInCatalog)
	}
	current, hasCurrent := "", false
	if installed.Revision != nil {
		if v, ok := installed.Revision.Manifest.Get("version"); ok {
			current, hasCurrent = asString(v)
		}
	}
	if hasCurrent && current != "" && CompareVersions(entry.Version, current) <= 0 {
		return fmt.Errorf("カタログに %s より新しい版はありません。", current)
	}
	if wrong := APIProblem(entry.API); wrong != "" {
		return errors.New(wrong)
	}
	data, err := m.Catalog.Fetch(ctx, entry)
	if err != nil {
		return err
	}
	if _, err := InstallRelease(m.Registry.Dir, entry, data); err != nil {
		return err
	}
	from := "?"
	if hasCurrent {
		from = current
	}
	audit(ManageEvent("Gasho:plugin.update", entry.Name+" "+from+" → "+entry.Version, device))
	m.Registry.Scan()
	return nil
}

func (m *Manager) remove(ctx context.Context, id, device string, audit Audit) error {
	entry, known := m.Registry.Get(id)
	shown := id
	if known && entry.Revision != nil {
		if v, ok := entry.Revision.Manifest.Get("name"); ok {
			if s, ok := asString(v); ok {
				shown = s
			}
		}
	}
	removed, err := RemovePluginFolder(m.Registry.Dir, id)
	if err != nil {
		return err
	}
	if !removed {
		return errors.New("このプラグインは入っていません。")
	}
	if err := Forget(ctx, id); err != nil {
		return err
	}
	link := ""
	if known && entry.Dev {
		link = " [link]"
	}
	audit(ManageEvent("Gasho:plugin.remove", shown+link, device))
	m.Registry.Scan()
	return nil
}
