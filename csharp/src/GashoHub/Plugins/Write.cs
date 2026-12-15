// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What browsers change of the plugins, kept in hub.db (SetEnabled, SetSetting, SetShared, DisableOtherThemes), what
// gasho-daemons are told to run (DaemonEntries), and the plugin folders swapped and removed:
// go/internal/plugins/write.go.

namespace Gasho.Hub.Plugins;

using System.Security.Cryptography;
using Gasho.Hub.Auth;
using Gasho.Hub.Db;

public static partial class plugins
{
    // ---- what hub.db keeps of plugins: the write side ----

    /// <summary>Enables or disables a plugin. The column machines held where the daemon part ran, when that could be
    /// chosen; the daemon part now runs on every working server, and "all" is written for an older Gasho server that
    /// reads it.</summary>
    public static void SetEnabled(db.DB ctx, string id, bool enabled) =>
        db.Exec(ctx, "INSERT INTO plugins (id, enabled, machines) VALUES (?, ?, '\"all\"') " +
            "ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, machines = excluded.machines", id, enabled ? 1L : 0L);

    static void setValue(db.DB ctx, string table, string id, string key, string json) =>
        db.Exec(ctx, "INSERT INTO " + table + " (plugin, key, value) VALUES (?, ?, ?) " +
            "ON CONFLICT(plugin, key) DO UPDATE SET value = excluded.value", id, key, json);

    /// <summary>Keeps a setting the Gasho server keeps (scope "server"), as JSON text.</summary>
    public static void SetSetting(db.DB ctx, string id, string key, string json) => setValue(ctx, "plugin_settings", id, key, json);

    /// <summary>Keeps a value of a plugin's web part (useSharedState), as JSON text already checked, so that its size is
    /// what was counted.</summary>
    public static void SetShared(db.DB ctx, string id, string key, string json) => setValue(ctx, "plugin_shared", id, key, json);

    /// <summary>Forgets a removed plugin: its state, its settings and its shared values.</summary>
    public static void Forget(db.DB ctx, string id)
    {
        foreach (string q in (string[])[
            "DELETE FROM plugins WHERE id = ?",
            "DELETE FROM plugin_settings WHERE plugin = ?",
            "DELETE FROM plugin_shared WHERE plugin = ?",
        ])
        {
            db.Exec(ctx, q, id);
        }
    }

    /// <summary>The record of an operation on plugins (the operations log), by the browser device.</summary>
    public static Dictionary<string, object?> ManageEvent(string @event, string summary, string device) => new()
    {
        ["machine"] = "",
        ["sessionId"] = "",
        ["event"] = @event,
        ["at"] = auth.NowMs(),
        ["summary"] = summary + " (by " + device + ")",
    };

    /// <summary>A plugin's name in its manifest ("" when it has none).</summary>
    static string name(Object? m) => asString(m?.Get("name").Value) ?? "";

    /// <summary>Keeps one theme (P16) enabled at a time: enabling or adding one (id, named themeName) disables the
    /// others enabled among entries. The operations to record.</summary>
    public static List<Dictionary<string, object?>> DisableOtherThemes(db.DB ctx, List<Entry> entries, string id, string themeName, string device)
    {
        var events = new List<Dictionary<string, object?>>();
        foreach (var e in entries)
        {
            if (e.Revision is null || e.ID == id || e.Revision.Manifest?.Has("theme") != true)
            {
                continue;
            }
            if (!Enabled(ctx, e.ID))
            {
                continue;
            }
            SetEnabled(ctx, e.ID, false);
            events.Add(ManageEvent("Gasho:plugin.enable", name(e.Revision.Manifest) + " [off]（" + themeName + " に切り替え）", device));
        }
        return events;
    }

    /// <summary>The plugins with a daemon part among entries, as gasho-daemons are told to run them
    /// (plugin_daemon_entries of the Rust gasho-hub).</summary>
    public static List<object?> DaemonEntries(db.DB ctx, List<Entry> entries)
    {
        var output = new List<object?>();
        foreach (var e in entries)
        {
            if (e.Revision?.Manifest is not { } manifest || !manifest.Has("daemon"))
            {
                continue;
            }
            bool run = Enabled(ctx, e.ID);
            var settings = Values(ctx, e.ID, manifest);
            var entry = new Dictionary<string, object?> { ["id"] = e.ID, ["hash"] = e.Revision.Hash, ["run"] = run, ["settings"] = settings };
            if (manifest.Get("permissions").Value is List<object?> list && list.Contains("session.notification"))
            {
                entry["sessionStop"] = true;
            }
            output.Add(entry);
        }
        return output;
    }

    // ---- the plugins folder ----

    static string randomHex() => Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(4));

    /// <summary>Puts a plugin's folder made aside (made, inside the plugins folder) in place of the plugin id, so that
    /// the Gasho server never reads a half-written plugin: the old folder (or link) is moved away first and removed
    /// after.</summary>
    public static void SwapPluginFolder(string pluginsDir, string id, string made)
    {
        string target = filepath.Join(pluginsDir, id);
        string old = filepath.Join(pluginsDir, "." + id + "-old-" + randomHex());
        bool had = lstat(target) is not null;
        if (had)
        {
            rename(target, old);
        }
        try
        {
            rename(made, target);
        }
        catch (GoError)
        {
            if (had)
            {
                try
                {
                    rename(old, target);
                }
                catch (GoError)
                {
                }
            }
            throw;
        }
        if (had)
        {
            // A folder, or a link (removeAll removes the link, not what it points at).
            try
            {
                removeAll(old);
            }
            catch (GoError)
            {
            }
        }
    }

    /// <summary>Removes a plugin's folder, or only the link for one being developed; false when there is none.</summary>
    public static bool RemovePluginFolder(string pluginsDir, string id)
    {
        if (id == "" || strings.ContainsAny(id, "/\\") || id.StartsWith('.'))
        {
            return false;
        }
        string target = filepath.Join(pluginsDir, id);
        if (lstat(target) is not { } st)
        {
            return false;
        }
        if (st.Dir)
        {
            removeAll(target);
            return true;
        }
        try
        {
            System.IO.File.Delete(target);
        }
        catch (Exception e) when (isFsError(e))
        {
            throw pathError("remove", target, e);
        }
        return true;
    }
}
