// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Adding plugins from the catalog, updating them and removing them, for browsers (Manager), and putting a release in
// the plugins folder (InstallRelease): go/internal/plugins/install.go.

namespace Gasho.Hub.Plugins;

using Gasho.Hub.Catalog;
using Gasho.Hub.Db;
using Gasho.Hub.Tgz;

public static partial class plugins
{
    /// <summary>Puts a plugin's release (tgz, the file of entry in the catalog) in the plugins folder, in place of the
    /// one there (made aside, then swapped), once its files pass the checks and are what the catalog says: its manifest
    /// (install_release of the Rust gasho-hub). The error is said for the plugins screen.</summary>
    public static Object InstallRelease(string pluginsDir, catalog.Entry entry, byte[] data)
    {
        var archive = tgz.Read(data, new tgz.Limits { MaxBytes = MaxBytes, MaxFiles = MaxFiles });
        mkdirAll(pluginsDir);
        // Made inside the plugins folder (on the same disk, for the swap); the registry leaves out names starting with ".".
        string made = filepath.Join(pluginsDir, "." + entry.ID + "-new-" + randomHex());
        try
        {
            if (Path.Exists(made))
            {
                throw new GoError($"mkdir {made}: {syscall.Text(syscall.EEXIST)}");
            }
            mkdirAll(made);
            foreach (string d in archive.Dirs)
            {
                mkdirAll(filepath.Join(made, d));
            }
            foreach (var f in archive.Files)
            {
                string to = filepath.Join(made, f.Path);
                mkdirAll(filepath.Dir(to));
                writeFile(to, f.Data);
                if (!OperatingSystem.IsWindows())
                {
                    try
                    {
                        System.IO.File.SetUnixFileMode(to, mode644);
                    }
                    catch (Exception e) when (isFsError(e))
                    {
                    }
                }
            }
            var read = ReadPluginFolder(made, "");
            string m(string k) => asString(read.Manifest?.Get(k).Value) ?? "";
            if (m("id") != entry.ID)
            {
                throw new GoError($"中身の id（{m("id")}）がカタログ（{entry.ID}）と違います。");
            }
            if (m("version") != entry.Version)
            {
                throw new GoError($"中身の版（{m("version")}）がカタログ（{entry.Version}）と違います。");
            }
            SwapPluginFolder(pluginsDir, entry.ID, made);
            return read.Manifest!;
        }
        catch (GoError)
        {
            try
            {
                removeAll(made);
            }
            catch (GoError)
            {
            }
            throw;
        }
    }

    /// <summary>Records an operation (the operations log) and shows it to browsers.</summary>
    public delegate void Audit(Dictionary<string, object?> @event);

    const string notInCatalog = "カタログにこのプラグインはありません。一覧を読み直してください。";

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
        /// on the database ctx. The error (a GoError) is the answer to give the browser.</summary>
        public async Task Manage(db.DB ctx, string kind, string id, string device, Audit audit, CancellationToken ct)
        {
            switch (kind)
            {
                case "plugin.install":
                    await install(ctx, id, device, audit, ct);
                    return;
                case "plugin.update":
                    await update(ctx, id, device, audit, ct);
                    return;
                default:
                    remove(ctx, id, device, audit);
                    return;
            }
        }

        async Task install(db.DB ctx, string id, string device, Audit audit, CancellationToken ct)
        {
            var entry = Catalog!.Find(id) ?? throw errors.New(notInCatalog);
            bool installed = Registry!.Get(id) is not null;
            if (installed || lstat(filepath.Join(Registry.Dir, id)) is not null)
            {
                throw errors.New($"{entry.Name} はすでに入っています。");
            }
            string wrong = APIProblem(entry.API);
            if (wrong != "")
            {
                throw errors.New(wrong);
            }
            byte[] data = await Catalog.Fetch(entry, ct);
            // Before the files, so that it is enabled from the start even when a state of it was left behind.
            SetEnabled(ctx, id, true);
            Object manifest;
            try
            {
                manifest = InstallRelease(Registry.Dir, entry, data);
            }
            catch (GoError)
            {
                try
                {
                    Forget(ctx, id);
                }
                catch (GoError)
                {
                }
                throw;
            }
            audit(ManageEvent("Gasho:plugin.install", entry.Name + " " + entry.Version, device));
            // Before the scan, so that browsers never hear of two themes enabled.
            if (manifest.Has("theme"))
            {
                foreach (var e in DisableOtherThemes(ctx, Registry.Entries(), id, name(manifest), device))
                {
                    audit(e);
                }
            }
            Registry.Scan();
        }

        async Task update(db.DB ctx, string id, string device, Audit audit, CancellationToken ct)
        {
            var installed = Registry!.Get(id) ?? throw errors.New("このプラグインは入っていません。");
            if (installed.Dev)
            {
                throw errors.New("開発中のプラグイン（リンクしたもの）は、カタログから更新しません。");
            }
            var entry = Catalog!.Find(id) ?? throw errors.New(notInCatalog);
            string? current = null;
            if (installed.Revision?.Manifest?.Get("version") is (var v, true))
            {
                current = asString(v);
            }
            if (current is { Length: > 0 } && CompareVersions(entry.Version, current) <= 0)
            {
                throw errors.New($"カタログに {current} より新しい版はありません。");
            }
            string wrong = APIProblem(entry.API);
            if (wrong != "")
            {
                throw errors.New(wrong);
            }
            byte[] data = await Catalog.Fetch(entry, ct);
            InstallRelease(Registry.Dir, entry, data);
            audit(ManageEvent("Gasho:plugin.update", entry.Name + " " + (current ?? "?") + " → " + entry.Version, device));
            Registry.Scan();
        }

        void remove(db.DB ctx, string id, string device, Audit audit)
        {
            var entry = Registry!.Get(id);
            string shown = id;
            if (entry?.Revision?.Manifest?.Get("name") is (string s, true))
            {
                shown = s;
            }
            if (!RemovePluginFolder(Registry.Dir, id))
            {
                throw errors.New("このプラグインは入っていません。");
            }
            Forget(ctx, id);
            audit(ManageEvent("Gasho:plugin.remove", shown + (entry is { Dev: true } ? " [link]" : ""), device));
            Registry.Scan();
        }
    }
}
