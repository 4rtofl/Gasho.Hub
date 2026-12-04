// Package plugins is the plugins installed on the Gasho server: plugins.ts and plugin-hub.ts of the TypeScript
// gasho-hub (4rtofl/Gasho 3cbef57; docs/plugins.md), and src/plugins.rs, src/relay/plugins.rs and
// src/relay/hub_plugins.rs of the Rust one.
//
// Each plugin is a folder in the plugins folder (GASHO_PLUGINS_DIR), a copy (plugin add) or a link to a folder being
// developed (plugin add --link). The Registry reads and checks each folder (CheckManifest), and takes the SHA-256 of
// its files as the plugin's version: what passed the checks is copied to a folder of that version in the cache
// (GASHO_PLUGIN_CACHE), and served from there (FilePath), so that browsers never get a build that is half written,
// and a version they loaded keeps its files. The folders are watched: a change shows up as a new version (hot
// reload), or, when the new files fail the checks, as an error while the version before stays in use.
//
// Only what the relay needs to tell browsers which plugins are installed and how they stand is here so far:
// snapshot.plugins (Infos, with Enabled, Values and Shared from hub.db, and DaemonStateOf for the relay to say how
// each daemon part stands) and snapshot.pluginEvents (Retained). Enabling plugins, their settings and shared values
// (plugin.enable, plugin.setting, plugin.shared), the calls of web parts and the events of daemon parts, and adding,
// updating and removing plugins (from the catalog, package catalog) come with the write side.
package plugins
