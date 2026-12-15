// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package relay is the WebSocket relay of gasho-hub (the Hub class of hub.ts of the TypeScript gasho-hub,
// 4rtofl/Gasho.Legacy 3cbef57; src/relay/ of the Rust one): working servers' gasho-daemons on /ws/daemon, browsers on
// /ws/client. It runs on the connections package ws takes, and reaches hub.db through the application's context
// (package store).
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
// This file is go/internal/relay/relay.go: the close codes, Sources, the state of the relay, the event loop and what one
// event sends. The registration table of the types of message is Table.cs; the connections are Conn.cs; hello and
// welcome are Daemon.cs, the snapshot Client.cs.

namespace Gasho.Hub.Relay;

using System.Threading.Channels;
using Gasho.Hub.Auth;
using Gasho.Hub.Beta;
using Gasho.Hub.Db;
using Gasho.Hub.HubLog;
using Gasho.Hub.Plugins;
using Gasho.Hub.Store;
using Gasho.Hub.Version;
using Gasho.Hub.WebSocket;

public static partial class relay
{
    /// <summary>The close code of the protocol for credentials that are not right.</summary>
    public const websocket.StatusCode CloseInvalidCredentials = (websocket.StatusCode)4001;

    /// <summary>The close code of the protocol for a connection replaced by a newer one of the same device.</summary>
    public const websocket.StatusCode CloseReplaced = (websocket.StatusCode)4002;

    /// <summary>The close code of the protocol for a connection that is not allowed.</summary>
    public const websocket.StatusCode CloseUnauthorized = (websocket.StatusCode)4401;

    /// <summary>Closes a gasho-senju's connection while the Beta feature senju is not enabled (docs/senju.md).</summary>
    public const websocket.StatusCode CloseSenjuDisabled = (websocket.StatusCode)4003;

    /// <summary>The plugin API this Gasho server gives (plugins.ts).</summary>
    public const string PluginAPI = plugins.API;

    /// <summary>How long the relay waits for one message to be written before it goes on to the next.</summary>
    internal static readonly TimeSpan writeWait = TimeSpan.FromMilliseconds(200);

    /// <summary>How often revocations made from the command line (another process) are looked for; connections are
    /// pinged as often (ws.Relay.Heartbeat).</summary>
    internal static readonly TimeSpan heartbeat = TimeSpan.FromSeconds(30);

    internal static readonly TimeSpan requestTimeout = TimeSpan.FromSeconds(15);
    internal static readonly TimeSpan launchTimeout = TimeSpan.FromSeconds(45);
    internal static readonly TimeSpan inputTimeout = TimeSpan.FromSeconds(150);
    internal static readonly TimeSpan forkTimeout = TimeSpan.FromSeconds(90);
    internal static readonly TimeSpan renameTimeout = TimeSpan.FromSeconds(45);
    internal static readonly TimeSpan removeTimeout = TimeSpan.FromSeconds(30);
    internal static readonly TimeSpan worktreeRemoveTimeout = TimeSpan.FromSeconds(150);
    internal static readonly TimeSpan cloneTimeout = TimeSpan.FromSeconds(630);
    internal static readonly TimeSpan stopTimeout = TimeSpan.FromSeconds(60);

    /// <summary>gasho-daemon reads up to 3 pages of repositories, each in 20 seconds at most (repo.cloneable).</summary>
    internal static readonly TimeSpan cloneableTimeout = TimeSpan.FromSeconds(65);

    // gasho-daemon waits up to 10 seconds for the URL of a login, 30 for a login to finish with the code given, 60 for a
    // change of the default account (Codex's app-server is started again), and 15 for the rest.
    internal static readonly TimeSpan accountTimeout = TimeSpan.FromSeconds(20);
    internal static readonly TimeSpan loginCodeTimeout = TimeSpan.FromSeconds(40);
    internal static readonly TimeSpan defaultAccountTimeout = TimeSpan.FromSeconds(70);

    /// <summary>How long a read of a working server's plan usage is waited for.</summary>
    public static readonly TimeSpan UsageWait = TimeSpan.FromSeconds(100);

    /// <summary>How long a page said to be on screen is taken to be, without hearing from it.</summary>
    internal const long presenceTTL = 60_000;

    /// <summary>How many of the latest events a browser is given as it connects (snapshot.events), and so how many
    /// hooks of tools are kept (toolHooks).</summary>
    internal const int recentEvents = 200;

    internal const string defaultAgentKey = "default_agent";

    // Claude Code's defaults; those of an agent that lists its models are agentDefaultKeys.
    internal const string defaultEffortKey = "default_effort";
    internal const string defaultModelKey = "default_model";

    /// <summary>Holds the kinds of notification the screens show on their home, as a JSON array; absent: all.</summary>
    internal const string homeKindsKey = "home_notification_kinds";

    /// <summary>Why an answer to a question that Claude Code now asks in the terminal is refused.</summary>
    internal const string unanswerable = "この質問は Gasho から答えられなくなりました。端末で答えてください。";

    internal const string filesTooOld = "この working server の gasho-daemon は古いため、ファイルを扱えません。gasho-daemon を 0.11.0 以上に更新してください。";

    /// <summary>Why commands are held while the Gasho server updates itself.</summary>
    public const string Updating = "Gasho サーバーを更新しています。起動し直したら、もう一度試してください。";

    /// <summary>Where the defaults of an agent that lists its models (AgentDefault) are kept in meta, by agent and field.
    /// </summary>
    internal static readonly Dictionary<string, Dictionary<string, string>> agentDefaultKeys = new(StringComparer.Ordinal)
    {
        ["codex"] = new(StringComparer.Ordinal) { ["model"] = "default_model_codex", ["effort"] = "default_effort_codex" },
        ["antigravity"] = new(StringComparer.Ordinal) { ["model"] = "default_model_antigravity", ["effort"] = "default_effort_antigravity" },
        ["qwen"] = new(StringComparer.Ordinal) { ["model"] = "default_model_qwen", ["effort"] = "default_effort_qwen" },
    };

    // The versions of gasho-daemon that first did these.
    internal static readonly long[] sessionActionsSince = [0, 9];
    internal static readonly long[] folderActionsSince = [0, 10];
    internal static readonly long[] filesSince = [0, 11];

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
    /// <summary>A message to send to a connection once the event that made it is taken (flush).</summary>
    internal readonly record struct outgoing(conn c, @out o);

    /// <summary>The relay. Its state is the event loop's alone.
    ///
    /// What a feature keeps of its own (its fields, here and in conn) it declares in its own file: Hub and conn are
    /// partial. What it does as a message comes it registers in the table (Table.cs); what it does at a step of the
    /// skeleton (New, hello, the snapshot, a connection closed), it writes as the partial method the skeleton calls
    /// there, which does nothing until it is written.</summary>
    public sealed partial class Hub
    {
        /// <summary>Reaches hub.db.</summary>
        internal readonly db.DB ctx;
        internal readonly Sources src;

        /// <summary>The events waiting to be taken.</summary>
        readonly Channel<Action> events = Channel.CreateUnbounded<Action>(new UnboundedChannelOptions { SingleReader = true });

        /// <summary>Set by Stop: nothing is sent any more.</summary>
        volatile bool stopped;

        /// <summary>The working servers known, by id, in the order they became known (order; by name, from hub.db,
        /// first).</summary>
        internal readonly Dictionary<string, Dictionary<string, object?>> machines = new(StringComparer.Ordinal);
        internal readonly List<string> order = [];

        /// <summary>What each working server last told of its memory (machine.memory), by machine id.</summary>
        internal readonly Dictionary<string, object?> memory = new(StringComparer.Ordinal);

        /// <summary>The connections of the working servers said hello, by machine id; daemonConns all daemons' open.
        /// </summary>
        internal readonly Dictionary<string, conn> daemons = new(StringComparer.Ordinal);
        internal readonly HashSet<conn> daemonConns = [];

        /// <summary>The browsers' connections, in the order they connected.</summary>
        internal readonly List<conn> clients = [];

        ulong seq;

        /// <summary>Why commands wait (the Gasho server updates itself), or "".</summary>
        internal string holding = "";

        /// <summary>Counts the timers set (usage.go's generations of a read).</summary>
        internal ulong timers;

        List<outgoing> outbox = [];
        long inFlight;

        /// <summary>Looks for revocations every heartbeat, for as long as the process runs.</summary>
        internal Timer? revocations;

        Hub(db.DB ctx, Sources src)
        {
            this.ctx = ctx;
            this.src = src;
        }

        /// <summary>relay.New.</summary>
        internal static Hub start(db.DB ctx, Sources src)
        {
            var kept = store.LoadMachines(ctx);
            var h = new Hub(ctx, src);
            h.startBeta();
            h.startSenju();
            foreach (var m in kept)
            {
                string id = (string)m["id"]!;
                // What an earlier gasho-hub kept is told to browsers while the working server is offline.
                h.keptMachine(m);
                m["sessionsSeq"] = 0L;
                h.machines[id] = m;
                h.order.Add(id);
            }
            h.startHeadings();
            _ = Task.Run(h.run);
            // Devices revoked from the command line (another process) are found here.
            h.revocations = new Timer(_ => h.enqueue(h.checkRevocations), null, heartbeat, heartbeat);
            return h;
        }

        // ---- what happens outside, to take in turn ----

        /// <summary>Called as the Gasho server stops, before its connections are cut: nothing is sent any more, as the
        /// TypeScript gasho-hub exits at once on SIGTERM. Without it, a connection cut before another (a gasho-daemon's)
        /// could still be told of to the other (the machine offline), which the TypeScript gasho-hub never sends.
        /// </summary>
        public void Stop() => stopped = true;

        /// <summary>Closes the connections of a device revoked (/api/devices), and takes its machine off the browsers.
        /// </summary>
        public void DeviceRevoked(string id) => enqueue(() => disconnectRevoked([id]));

        /// <summary>Tells the browsers of a working server renamed.</summary>
        public void DeviceRenamed(string id, string name) => enqueue(() =>
        {
            if (machines.TryGetValue(id, out var m))
            {
                m["name"] = name;
                broadcastMachine(id);
            }
            senjuRenamed(id, name);
        });

        /// <summary>Tells the browsers of the plugin catalog read again.</summary>
        public void CatalogChanged() => enqueue(() => broadcast(obj(("type", "plugin.catalog"), ("catalog", catalog()))));

        /// <summary>Tells the browsers of the latest published versions (looked up again, or asked for again).</summary>
        public void LatestChanged(object? latest) => enqueue(() => broadcast(obj(("type", "latest"), ("latest", latest))));

        /// <summary>Tells the browsers of the Gasho server's own state (its update).</summary>
        public void ServerChanged() => enqueue(() => broadcastServer());

        /// <summary>Makes commands wait with why (the Gasho server updates itself), or takes them again ("").</summary>
        public void Hold(string why) => enqueue(() =>
        {
            // Plugin calls and changes too (onPluginClientMessage).
            holding = why;
        });

        /// <summary>Tells browsers and gasho-daemons of a plugin, its files, its state or its settings changed: the
        /// registry read the plugins folder again (generation: its change, taken in once).</summary>
        public void PluginsChanged(ulong generation) => enqueue(() => onPluginsChanged(generation));

        /// <summary>The commands under way (waiting for a working server's answer), with the plugin calls waiting for
        /// one and the plugins being added, updated or removed, for an update to wait for.</summary>
        public int InFlight() => (int)Interlocked.Read(ref inFlight);

        // ---- the event loop ----

        /// <summary>Hands something to take to the event loop.</summary>
        internal void enqueue(Action f) => events.Writer.TryWrite(f);

        /// <summary>Takes what happens, one at a time, for as long as the process runs.</summary>
        async Task run()
        {
            var reader = events.Reader;
            while (await reader.WaitToReadAsync().ConfigureAwait(false))
            {
                while (reader.TryRead(out var f))
                {
                    try
                    {
                        f();
                    }
                    catch (Exception e)
                    {
                        hublog.Log($"relay error {e.Message}");
                    }
                    long n = 0;
                    commandsInFlight(ref n);
                    pluginsInFlight(ref n);
                    Interlocked.Exchange(ref inFlight, n);
                    await flush().ConfigureAwait(false);
                }
            }
        }

        /// <summary>Takes f in turn after d; f finds nothing to do when what it waited for is over.</summary>
        internal void after(TimeSpan d, Action f) => _ = Task.Delay(d).ContinueWith(_ => enqueue(f), TaskScheduler.Default);

        // ---- sending ----

        /// <summary>Queues a message for a connection, written once the event is taken (flush).</summary>
        internal void send(conn? c, object? msg) => sendBytes(c, encode(msg));

        internal void sendBytes(conn? c, byte[] text)
        {
            if (c is not null)
            {
                outbox.Add(new outgoing(c, new @out { text = text }));
            }
        }

        /// <summary>Queues a close with its code; the connection's writer sends nothing after it.</summary>
        internal void close(conn c, websocket.StatusCode code, string reason) =>
            outbox.Add(new outgoing(c, new @out { code = code, reason = reason }));

        internal void broadcast(object? msg)
        {
            byte[] text = encode(msg);
            foreach (var c in clients)
            {
                sendBytes(c, text);
            }
        }

        internal void broadcastMachine(string id)
        {
            if (machines.TryGetValue(id, out var m))
            {
                broadcast(obj(("type", "machine"), ("machine", m)));
            }
        }

        /// <summary>Hands what one event sent to the connections' writers, all at once and in the order it was made,
        /// then waits until each is written (or took too long). Everything one event sends goes out together, as the
        /// TypeScript gasho-hub wrote it to the sockets in one turn: a peer that closes on the first message still gets
        /// the rest (a message handed out only once the one before was written would be refused by a peer that closed
        /// meanwhile).</summary>
        async Task flush()
        {
            var all = outbox;
            outbox = [];
            if (stopped)
            {
                return;
            }
            var waits = new List<Task>(all.Count);
            foreach (var x in all)
            {
                x.o.written = new TaskCompletionSource(TaskCreationOptions.RunContinuationsAsynchronously);
                // Terminal output, and what goes to a connection with terminal output still to write, is not waited
                // for: a slow browser's terminal would hold up every other relay (terminal.go).
                if (x.c.push(x.o) && !x.o.terminal && Interlocked.Read(ref x.c.terminalQueued) == 0)
                {
                    waits.Add(x.o.written.Task);
                }
            }
            foreach (var written in waits)
            {
                await Task.WhenAny(written, Task.Delay(writeWait)).ConfigureAwait(false);
            }
        }

        // ---- helpers ----

        internal ulong nextSeq() => ++seq;

        internal bool isClient(conn c) => clients.Contains(c);

        internal bool removeClient(conn c) => clients.Remove(c);

        /// <summary>The connections of the working servers said hello, in the order of the machines.</summary>
        internal List<conn> daemonList()
        {
            var list = new List<conn>();
            foreach (string id in order)
            {
                if (daemons.TryGetValue(id, out var d))
                {
                    list.Add(d);
                }
            }
            return list;
        }

        internal List<object?> machineList()
        {
            var list = new List<object?>(order.Count);
            foreach (string id in order)
            {
                list.Add(machines[id]);
            }
            return list;
        }

        /// <summary>Forgets a working server; false when it was not known.</summary>
        internal bool removeMachine(string id)
        {
            if (!machines.Remove(id))
            {
                return false;
            }
            machineRemoved(id);
            order.Remove(id);
            return true;
        }

        /// <summary>Writes to hub.db what the relay keeps (what: its table), and says how it went (writes.go): a write
        /// that fails does not stop the relay.</summary>
        internal void kept(string what, Action write)
        {
            Exception? err = null;
            try
            {
                write();
            }
            catch (Exception e)
            {
                err = e;
            }
            keptWrite(what, err);
        }

        // ---- what Sources give, or their defaults ----

        internal object? catalog() => src.Catalog is not null ? src.Catalog() : obj(("plugins", new List<object?>()));

        internal object? latest()
        {
            if (src.Latest is not null && src.Latest() is (var v, true))
            {
                return v;
            }
            return undefined;
        }

        internal Dictionary<string, object?> serverSource() => src.Server is not null ? clone(src.Server()) : ServerInfo("");

        internal object? pushInfo(string device) =>
            src.PushInfo is not null ? src.PushInfo(ctx, device) : obj(("subscriptions", new List<object?>()));

        /// <summary>Starts updating the Gasho server (hub.update).</summary>
        internal Dictionary<string, object?> update(string to)
        {
            if (src.Update is not null)
            {
                return src.Update(to);
            }
            object? reason = get(serverSource().GetValueOrDefault("update"), "reason");
            if (!defined(reason))
            {
                reason = "Gasho からは更新できません。";
            }
            return obj(("ok", false), ("error", reason));
        }

        // ---- the steps of the skeleton the features fill in (each does nothing until its file writes it) ----

        /// <summary>New: the On/Off chosen for the Beta features, read from hub.db (beta.go, 4rtofl/Gasho.Hub#215).
        /// </summary>
        partial void startBeta();

        /// <summary>New: the Senjus hub.db knows, and whether they are taken (senju.go).</summary>
        partial void startSenju();

        /// <summary>New: a working server hub.db keeps, as it is told to browsers while it is offline: its sessions
        /// checked (sessionsOf, sessions.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void keptMachine(Dictionary<string, object?> m);

        /// <summary>New: the headings placed (placeHeadings, headings.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void startHeadings();

        /// <summary>After each event: the commands waiting for a working server's answer (client.go,
        /// 4rtofl/Gasho.Hub#208), added to n.</summary>
        partial void commandsInFlight(ref long n);

        /// <summary>After each event: the plugin calls waiting for an answer and the plugins being added, updated or
        /// removed (plugins.go, 4rtofl/Gasho.Hub#215), added to n.</summary>
        partial void pluginsInFlight(ref long n);

        /// <summary>A working server forgotten (removeMachine): what is kept of it apart from the machines (sessions.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void machineRemoved(string id);

        /// <summary>A write to hub.db done (kept): its failure, or null, told (dbWrites, writes.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void keptWrite(string what, Exception? err);

        /// <summary>PluginsChanged (plugins.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void onPluginsChanged(ulong generation);

        /// <summary>ServerChanged: the Gasho server's own state told to every browser (broadcastServer, client.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void broadcastServer();
    }

    /// <summary>Makes the relay with the working servers hub.db knows, and starts taking what happens.</summary>
    public static Hub New(db.DB ctx, Sources src) => Hub.start(ctx, src);

    internal static long now() => auth.NowMs();

    internal static string newID() => Guid.NewGuid().ToString();

    /// <summary>The Gasho server itself for browsers (ServerSource.info of the Rust gasho-hub): its version, its plugin
    /// API, the build of the screen it serves (web: left out when "", as gasho-hub serves none since gasho-web took the
    /// screen over) and its update: as one run from a clone here; the Gasho server puts its updater's (package
    /// selfupdate) in its place (Sources.Server).</summary>
    public static Dictionary<string, object?> ServerInfo(string web)
    {
        var info = obj(
            ("version", version.Version),
            ("pluginApi", PluginAPI),
            ("update", obj(("canUpdate", false), ("reason", RepoUpdateReason))));
        if (web != "")
        {
            info["web"] = web;
        }
        return info;
    }
}
