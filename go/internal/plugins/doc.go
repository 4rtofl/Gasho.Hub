// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package plugins is the plugins installed on the Gasho server: plugins.ts and plugin-hub.ts of the TypeScript
// gasho-hub (4rtofl/Gasho.Legacy 3cbef57; docs/plugins.md), and src/plugins.rs, src/relay/plugins.rs and
// src/relay/hub_plugins.rs of the Rust one.
//
// Each plugin is a folder in the plugins folder (GASHO_PLUGINS_DIR), a copy (plugin add) or a link to a folder being
// developed (plugin add --link). The Registry reads and checks each folder (CheckManifest), and takes the SHA-256 of
// its files as the plugin's version: what passed the checks is copied to a folder of that version in the cache
// (GASHO_PLUGIN_CACHE), and served from there (ComponentPath), so that no one gets a build that is half written. The
// folders are watched: a change shows up as a new version (hot reload), or, when the new files fail the checks, as an
// error while the version before stays in use. The copy of the version in use is made again from the plugin's folder
// when it is gone from the cache, or lacks files.
//
// What browsers see of them is Infos (with Enabled, Values and Shared from hub.db, and DaemonStateOf for the relay to
// say how each daemon part stands); what gasho-daemons are told to run is DaemonEntries. What browsers change of them
// is kept here too (SetEnabled, SetSetting, SetShared, DisableOtherThemes). Manager adds plugins from the catalog
// (package catalog; InstallRelease, of a release read with package tgz), updates and removes them.
//
// The parts of a plugin are WebAssembly components (plugin API 2: gasho-plugin.json `wasm`; docs/wasm-plugins.md):
// CheckManifest checks them, the Registry keeps the SHA-256 and size of each (Revision.Components) and finds it by its
// SHA-256 (ComponentPath), for package files to serve, and DaemonEntries tells gasho-daemons of them. The parts of the
// plugin API 1 (`web`, a web.js for browsers; `daemon`, a daemon.js for gasho-daemon) are run no more
// (4rtofl/Gasho.Epic#1702): they are read past in a plugin whose components draw, and a plugin with nothing else to draw
// is of the old make (ErrOldMake), which is not installed; one installed before stays in the list, with why it does not
// run (Entry.Old).
package plugins
