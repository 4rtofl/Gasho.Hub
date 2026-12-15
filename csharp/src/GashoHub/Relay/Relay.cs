// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package relay is the WebSocket relay of gasho-hub (the Hub class of hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho
// 3cbef57; src/relay/ of the Rust one): working servers' gasho-daemons on /ws/daemon, browsers on /ws/client. It runs
// on the connections package ws takes, and reaches hub.db through the application's context (package store).
//
// Everything that happens (a message read, a connection opened or closed, a timer, a device revoked) is taken by one
// goroutine, one at a time, in the order it happened, as the TypeScript gasho-hub's single thread took it. What one
// event sends goes out once it is taken, in the order it was made: every message is handed to its connection's writer
// at once (each writer sends its own in order), and the next event waits until they are written (or for WRITE_WAIT
// each), as the TypeScript gasho-hub wrote what one event sent in one turn.
//
// What other features fill in (the plugin catalog, the plugins, the latest versions, the Gasho server's own info and
// update, Web Push) comes through Sources; what it does for plugins is in plugins.go. The parts of files for /media/
// are read through Media (media.go).
//
// This file is go/internal/relay/relay.go: the loop, Sources, the registration table, the snapshot, hello and welcome.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Beta;
using Gasho.Hub.Db;
using Gasho.Hub.Plugins;
using Gasho.Hub.WebSocket;

public static partial class relay
{
    /// <summary>The close code of the protocol for credentials that are not right.</summary>
    public const websocket.StatusCode CloseInvalidCredentials = (websocket.StatusCode)4001;

    /// <summary>The close code of the protocol for a connection replaced by a newer one of the same device.</summary>
    public const websocket.StatusCode CloseReplaced = (websocket.StatusCode)4002;

    /// <summary>The close code of the protocol for a connection that is not allowed.</summary>
    public const websocket.StatusCode CloseUnauthorized = (websocket.StatusCode)4401;

    /// <summary>The plugin API this Gasho server gives (plugins.ts).</summary>
    public const string PluginAPI = plugins.API;

    /// <summary>How long a read of a working server's plan usage is waited for.</summary>
    public static readonly TimeSpan UsageWait = TimeSpan.FromSeconds(100);

    /// <summary>Why commands are held while the Gasho server updates itself.</summary>
    public const string Updating = "Gasho サーバーを更新しています。起動し直したら、もう一度試してください。";

    /// <summary>Why a Gasho server run from a clone of its repository cannot be updated from Gasho
    /// (self_update::repo_info of the Rust gasho-hub; package selfupdate says it too).</summary>
    public const string RepoUpdateReason = "リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して go build し直し、Gasho サーバーを動かし直してください。";

    /// <summary>What the relay hands on from other features. Each may be null: a default stands in for it (no plugins,
    /// an empty catalog, no latest versions, a Gasho server that cannot update itself, no Web Push).</summary>
    public record struct Sources
    {
        /// <summary>The plugin catalog (snapshot.catalog, plugin.catalog). Default: {"plugins": []}.</summary>
        public Func<object?>? Catalog { get; set; }

        /// <summary>Reads the catalog again (plugin.catalog.get; refresh: whatever its age); every browser hears of it
        /// through CatalogChanged. Default: nothing.</summary>
        public Action<bool>? CatalogRead { get; set; }

        /// <summary>The installed plugins (snapshot.plugins, plugins; what gasho-daemons are told to run; the files of
        /// their daemon parts); the relay keeps what browsers change of them in hub.db (package plugins). Default: none.
        /// </summary>
        public plugins.Registry? Plugins { get; set; }

        /// <summary>Adds plugins from the catalog, updates and removes them (plugin.install, plugin.update,
        /// plugin.remove). Default: refused.</summary>
        public plugins.Manager? PluginManager { get; set; }

        /// <summary>The latest published versions (snapshot.latest), absent when Ok is false. Default: absent.</summary>
        public Func<(object? Latest, bool Ok)>? Latest { get; set; }

        /// <summary>Looks the latest versions up again now (latest.check); browsers hear of them through LatestChanged.
        /// Default: nothing.</summary>
        public Action? LatestCheck { get; set; }

        /// <summary>Is told that the release channel changed (server.channel.set): the latest versions are looked up
        /// again, of the new channel. Default: nothing.</summary>
        public Action? ChannelChanged { get; set; }

        /// <summary>The Gasho server itself: version, pluginApi, update (and web, the build of the screen of a version
        /// that serves one). The relay adds the default agent, effort and model. Default: this version, PluginAPI, and
        /// an update it cannot do.</summary>
        public Func<Dictionary<string, object?>>? Server { get; set; }

        /// <summary>Starts updating the Gasho server to version (hub.update): {"ok": true} or {"ok": false, "error":
        /// ...}. Default: refused with the reason of Server's update.</summary>
        public Func<string, Dictionary<string, object?>>? Update { get; set; }

        /// <summary>A browser's Web Push (ctx, device): its public key and its subscriptions (snapshot.push, push).
        /// Default: {"subscriptions": []}.</summary>
        public Func<db.DB, string, object?>? PushInfo { get; set; }

        /// <summary>Keeps a browser's subscription (ctx, device, subscription, kinds: push.subscribe). Default: nothing.
        /// </summary>
        public Action<db.DB, string, object?, object?>? PushSubscribe { get; set; }

        /// <summary>Forgets one (ctx, device, endpoint: push.unsubscribe). Default: nothing.</summary>
        public Action<db.DB, string, object?>? PushUnsubscribe { get; set; }

        /// <summary>The list of the Beta features (package beta). Default: beta.Defined, the list this Gasho server is
        /// built with.</summary>
        public beta.List? Beta { get; set; }

        /// <summary>Sends a notification by Web Push (n; label: the session's; badge: the app icon's; onScreen: the
        /// browsers with a page on screen, sent nothing). It is called in a task of its own. Default: nothing.</summary>
        public Action<Dictionary<string, object?>, string, int, List<string>>? Notify { get; set; }
    }

    /// <summary>The relay. Its state is the event loop's alone.</summary>
    public sealed partial class Hub
    {
        /// <summary>Called as the Gasho server stops, before its connections are cut: nothing is sent any more, as the
        /// TypeScript gasho-hub exits at once on SIGTERM. Without it, a connection cut before another (a gasho-daemon's)
        /// could still be told of to the other (the machine offline), which the TypeScript gasho-hub never sends.
        /// </summary>
        public void Stop() => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Closes the connections of a device revoked (/api/devices), and takes its machine off the browsers.
        /// </summary>
        public void DeviceRevoked(string id) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Tells the browsers of a working server renamed.</summary>
        public void DeviceRenamed(string id, string name) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Tells the browsers of the plugin catalog read again.</summary>
        public void CatalogChanged() => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Tells the browsers of the latest published versions (looked up again, or asked for again).</summary>
        public void LatestChanged(object? latest) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Tells the browsers of the Gasho server's own state (its update).</summary>
        public void ServerChanged() => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Makes commands wait with why (the Gasho server updates itself), or takes them again ("").</summary>
        public void Hold(string why) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>Tells browsers and gasho-daemons of a plugin, its files, its state or its settings changed: the
        /// registry read the plugins folder again (generation: its change, taken in once).</summary>
        public void PluginsChanged(ulong generation) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

        /// <summary>The commands under way (waiting for a working server's answer), with the plugin calls waiting for
        /// one and the plugins being added, updated or removed, for an update to wait for.</summary>
        public int InFlight() => throw new NotImplementedException("4rtofl/Gasho.Hub#221");
    }

    /// <summary>Makes the relay with the working servers hub.db knows, and starts taking what happens. ctx reaches
    /// hub.db (the application's).</summary>
    public static Hub New(db.DB ctx, Sources src) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");

    /// <summary>The Gasho server itself for browsers (ServerSource.info of the Rust gasho-hub): its version, its plugin
    /// API, the build of the screen it serves (web: left out when "", as gasho-hub serves none since gasho-web took the
    /// screen over) and its update: as one run from a clone here; the Gasho server puts its updater's (package
    /// selfupdate) in its place (Sources.Server).</summary>
    public static Dictionary<string, object?> ServerInfo(string web) => throw new NotImplementedException("4rtofl/Gasho.Hub#221");
}
