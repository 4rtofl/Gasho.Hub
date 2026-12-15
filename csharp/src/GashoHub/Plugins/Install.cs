// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Adding plugins from the catalog, updating them and removing them, for browsers (Manager), and putting a release in
// the plugins folder (InstallRelease): go/internal/plugins/install.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Catalog;
using Gasho.Hub.Db;

public static partial class plugins
{
    /// <summary>Puts a plugin's release (tgz, the file of entry in the catalog) in the plugins folder, in place of the
    /// one there (made aside, then swapped), once its files pass the checks and are what the catalog says: its manifest
    /// (install_release of the Rust gasho-hub). The error is said for the plugins screen.</summary>
    public static Object InstallRelease(string pluginsDir, catalog.Entry entry, byte[] data) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Records an operation (the operations log) and shows it to browsers.</summary>
    public delegate void Audit(Dictionary<string, object?> @event);

    /// <summary>Adds plugins from the catalog, updates them to the catalog's version, and removes them, for browsers
    /// (plugin.install, plugin.update, plugin.remove; Manager of the Rust gasho-hub's hub_plugins.rs). Each takes a
    /// while (the download): the relay runs it in a task of its own, and hears of what it records through audit. The
    /// registry is read again before it returns, so that what changed is known before the answer goes.</summary>
    public sealed class Manager
    {
        /// <summary>The installed plugins.</summary>
        public Registry? Registry { get; set; }

        /// <summary>The catalog they are added from.</summary>
        public catalog.Source? Catalog { get; set; }

        /// <summary>Does kind (plugin.install, plugin.update or plugin.remove) to the plugin id for the browser device,
        /// on the database ctx. The error is the answer to give the browser.</summary>
        public Task Manage(db.DB ctx, string kind, string id, string device, Audit audit, CancellationToken ct) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");
    }
}
