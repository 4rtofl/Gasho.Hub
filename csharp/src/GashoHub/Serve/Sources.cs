// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay shows of the other parts of gasho-hub (go/internal/serve/sources.go).

namespace Gasho.Hub.Serve;

using System.Threading.Channels;
using Gasho.Hub.Catalog;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.Latest;
using Gasho.Hub.Plugins;
using Gasho.Hub.Push;
using Gasho.Hub.Relay;
using Gasho.Hub.SelfUpdate;

public static partial class serve
{
    /// <summary>What the relay shows of the other parts of gasho-hub (relay::start of the Rust gasho-hub): the plugin
    /// catalog, the installed plugins, the latest versions, Web Push and the update of the Gasho server. The screen is
    /// gasho-web's (4rtofl/Gasho.Epic#4): ServerInfo has no build of a screen, so that no page reloads for one.</summary>
    sealed class features
    {
        internal required catalog.Source catalog;
        internal required plugins.Registry registry;
        // null when the latest versions are not looked up (GASHO_LATEST_CHECK=off).
        internal latest.Check? latest;
        internal required push.Push push;
        internal required db.DB appCtx;
        internal selfupdate.Updater? updater;

        /// <summary>Makes them; ctx is the application's (hub.db).</summary>
        internal static features New(db.DB ctx, string pluginsDir, string pluginCacheDir, selfupdate.Updater? u)
        {
            var p = Push.push.New(ctx, Push.push.SubjectFromEnv());
            var f = new features
            {
                catalog = Catalog.catalog.FromEnv(),
                registry = plugins.NewRegistry(pluginsDir, pluginCacheDir),
                push = p,
                appCtx = ctx,
                updater = u,
            };
            if (Latest.latest.Enabled())
            {
                f.latest = Latest.latest.New(Latest.latest.ReleasesLookup());
            }
            return f;
        }

        /// <summary>What the relay asks of them.</summary>
        internal relay.Sources sources()
        {
            var src = new relay.Sources
            {
                Catalog = () => catalog.Get(),
                Plugins = registry,
                PluginManager = new plugins.Manager { Registry = registry, Catalog = catalog },
                Server = () =>
                {
                    var info = relay.ServerInfo("");
                    if (updater is not null)
                    {
                        info["update"] = updater.Info();
                    }
                    return info;
                },
                PushInfo = (ctx, device) => push.Info(ctx, device),
                PushSubscribe = (ctx, device, subscription, kinds) => push.Subscribe(ctx, device, subscription, kinds),
                PushUnsubscribe = (ctx, device, endpoint) => push.Unsubscribe(ctx, device, endpoint),
                // Sent in the application's context: its database.
                Notify = (n, label, badge, onScreen) => push.Notify(appCtx, n, label, badge, onScreen, CancellationToken.None).GetAwaiter().GetResult(),
            };
            // A browser's "read again" (plugin.catalog.get): the catalog is read when older than its age, or now when
            // asked to refresh.
            src.CatalogRead = refresh =>
            {
                long age = Catalog.catalog.MaxAgeMs;
                if (refresh)
                {
                    age = 0;
                }
                catalog.Read(age, CancellationToken.None).GetAwaiter().GetResult();
            };
            if (updater is not null)
            {
                src.Update = updater.Start;
            }
            if (latest is { } l)
            {
                src.Latest = () => (l.Latest(), true);
                // latest.check: looked up again now; the browsers hear of it as it changes (start).
                src.LatestCheck = () => l.CheckNow(appCtx, true, CancellationToken.None).GetAwaiter().GetResult();
                // Looked up again, of the channel set (server.channel.set).
                src.ChannelChanged = () => l.ChannelChanged(appCtx, CancellationToken.None).GetAwaiter().GetResult();
            }
            return src;
        }

        /// <summary>Reads them and tells the relay what changes, until ct ends (relay::start and serve.rs of the Rust
        /// gasho-hub).</summary>
        internal void start(CancellationToken ct, db.DB appCtx, relay.Hub hub)
        {
            // Before the first scan, so that the relay takes in what it read (its generation) before any browser
            // connects.
            follow(ct, registry.Subscribe, () => hub.PluginsChanged(registry.Generation()));
            registry.Start(ct);
            follow(ct, catalog.Subscribe, hub.CatalogChanged);
            if (latest is { } l)
            {
                var (changes, stop) = l.Subscribe();
                _ = Task.Run(async () =>
                {
                    try
                    {
                        await foreach (var v in changes.ReadAllAsync(ct))
                        {
                            hub.LatestChanged(v);
                        }
                    }
                    catch (OperationCanceledException)
                    {
                    }
                    finally
                    {
                        stop();
                    }
                }, CancellationToken.None);
                l.Start(appCtx, CancellationToken.None);
            }
            catalog.Start(CancellationToken.None);
        }

        /// <summary>The files of the screen: the installed plugins' files for registered browsers, and a page that tells a
        /// browser that opens this Gasho server that gasho-web serves the screen, on webPort.</summary>
        internal files.Files files(db.DB appCtx, int webPort) => new()
        {
            WebPort = webPort,
            Registered = r => registeredBrowser(appCtx, r),
            PluginFile = registry.FilePath,
        };
    }

    static void follow(CancellationToken ct, Func<(ChannelReader<bool> Changed, Action Stop)> subscribe, Action changed)
    {
        var (changes, stop) = subscribe();
        _ = Task.Run(async () =>
        {
            try
            {
                await foreach (bool _ in changes.ReadAllAsync(ct))
                {
                    changed();
                }
            }
            catch (OperationCanceledException)
            {
            }
            finally
            {
                stop();
            }
        }, CancellationToken.None);
    }
}
