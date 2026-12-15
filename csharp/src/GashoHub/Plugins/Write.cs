// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What browsers change of the plugins, kept in hub.db (SetEnabled, SetSetting, SetShared, DisableOtherThemes), what
// gasho-daemons are told to run (DaemonEntries), and the plugin folders swapped and removed:
// go/internal/plugins/write.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Db;

public static partial class plugins
{
    /// <summary>Enables or disables a plugin. The column machines held where the daemon part ran, when that could be
    /// chosen; the daemon part now runs on every working server, and "all" is written for an older Gasho server that
    /// reads it.</summary>
    public static void SetEnabled(db.DB ctx, string id, bool enabled) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Keeps a setting the Gasho server keeps (scope "server"), as JSON text.</summary>
    public static void SetSetting(db.DB ctx, string id, string key, string json) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Keeps a value of a plugin's web part (useSharedState), as JSON text already checked, so that its size is
    /// what was counted.</summary>
    public static void SetShared(db.DB ctx, string id, string key, string json) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Forgets a removed plugin: its state, its settings and its shared values.</summary>
    public static void Forget(db.DB ctx, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The record of an operation on plugins (the operations log), by the browser device.</summary>
    public static Dictionary<string, object?> ManageEvent(string @event, string summary, string device) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Keeps one theme (P16) enabled at a time: enabling or adding one (id, named themeName) disables the
    /// others enabled among entries. The operations to record.</summary>
    public static List<Dictionary<string, object?>> DisableOtherThemes(db.DB ctx, List<Entry> entries, string id, string themeName, string device) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>The plugins with a daemon part among entries, as gasho-daemons are told to run them
    /// (plugin_daemon_entries of the Rust gasho-hub).</summary>
    public static List<object?> DaemonEntries(db.DB ctx, List<Entry> entries) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Puts a plugin's folder made aside (made, inside the plugins folder) in place of the plugin id, so that
    /// the Gasho server never reads a half-written plugin: the old folder (or link) is moved away first and removed
    /// after.</summary>
    public static void SwapPluginFolder(string pluginsDir, string id, string made) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Removes a plugin's folder, or only the link for one being developed; false when there is none.</summary>
    public static bool RemovePluginFolder(string pluginsDir, string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
}
