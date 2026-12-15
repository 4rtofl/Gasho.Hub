// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for plugins: plugin-hub.ts of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57), and
// src/relay/plugins.rs and src/relay/hub_plugins.rs of the Rust one. It tells browsers which plugins are installed and
// how they stand, tells each gasho-daemon which daemon parts to run (and hands it their code), relays the calls of web
// parts to daemon parts, and keeps which plugins are enabled, their settings and the values their web parts share
// between browsers (in hub.db, package plugins). It also adds, updates and removes plugins for browsers, from the
// catalog (plugins.Manager). The events of daemon parts go on to every browser; the last of each topic that asked for
// it (retain) is kept for browsers that connect later.
//
// go/internal/relay/plugins.go exports nothing; 4rtofl/Gasho.Hub#215 writes it.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Plugins;

public static partial class relay
{
    /// <summary>Why a plugin that is not installed cannot be used.</summary>
    internal const string noPlugin = "このプラグインはありません。";

    /// <summary>A string of a manifest ("" when it is not one).</summary>
    internal static string manifestString(plugins.Object? m, string key) => throw new NotImplementedException("4rtofl/Gasho.Hub#215");

    public sealed partial class Hub
    {
        /// <summary>A plugin installed, by its id; null for none (also for an id that is not a string, or without
        /// Sources.Plugins).</summary>
        internal plugins.Entry? pluginEntry(object? id) => throw new NotImplementedException("4rtofl/Gasho.Hub#215");

        /// <summary>Records an operation (the operations log) and shows it to browsers.</summary>
        internal void audit(Dictionary<string, object?> @event) => throw new NotImplementedException("4rtofl/Gasho.Hub#215");
    }
}
