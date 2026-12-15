// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for plugins: plugin-hub.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57), and
// src/relay/plugins.rs and src/relay/hub_plugins.rs of the Rust one. It tells browsers which plugins are installed and
// how they stand, tells each gasho-daemon which daemon parts to run (and hands it their code), relays the calls of web
// parts to daemon parts, and keeps which plugins are enabled, their settings and the values their web parts share
// between browsers (in hub.db, package plugins). It also adds, updates and removes plugins for browsers, from the
// catalog (plugins.Manager). The events of daemon parts go on to every browser; the last of each topic that asked for
// it (retain) is kept for browsers that connect later.
//
// go/internal/relay/plugins.go. What Go's Hub keeps in its field plugins is pluginHub here: a field named plugins would
// hide package plugins in Hub.

namespace Gasho.Hub.Relay;

using System.Text;
using Gasho.Hub.Json;
using Gasho.Hub.Plugins;
using Gasho.Hub.Store;

public static partial class relay
{
    /// <summary>The arguments of a call, at most (as JSON).</summary>
    internal const int maxParamsBytes = 64 * 1024;

    /// <summary>A daemon part's code that can be handed over the daemon's WebSocket (16 MB) with room to spare.</summary>
    internal const int maxCodeBytes = 15 * 1024 * 1024;

    /// <summary>The Gasho server waits this much longer than the daemon part may take, so that gasho-daemon's own
    /// answer arrives.</summary>
    internal static readonly TimeSpan relayMargin = TimeSpan.FromMilliseconds(3000);

    // An event's topic (characters) and data (as JSON, in bytes), at most.
    internal const int maxTopic = 100;
    internal const int maxEventBytes = 256 * 1024;

    // The shared values of a plugin's web part (useSharedState): a key (characters), one value (as JSON, in bytes), and
    // all of a plugin's keys and values together.
    internal const int maxSharedKey = 100;
    internal const int maxSharedBytes = 64 * 1024;
    internal const int maxSharedTotal = 256 * 1024;

    internal const string oldDaemon = "この working server の gasho-daemon は古いため、プラグインを使えません。gasho-daemon を更新してください。";

    /// <summary>Why a plugin that is not installed cannot be used.</summary>
    internal const string noPlugin = "このプラグインはありません。";

    /// <summary>A call of a web part, waiting for the working server's answer.</summary>
    sealed class pendingCall
    {
        internal ulong seq;
        internal conn client = null!;
        internal string clientRequestID = "";
        internal string machine = "";
    }

    /// <summary>What the relay keeps for plugins (PluginHub of the Rust gasho-hub).</summary>
    sealed class pluginHub
    {
        /// <summary>What each connected gasho-daemon said about the plugins it runs (only those that know plugins say
        /// anything).</summary>
        internal readonly Dictionary<string, plugins.DaemonStatus> status = new(StringComparer.Ordinal);

        internal readonly Dictionary<string, pendingCall> calls = new(StringComparer.Ordinal);

        /// <summary>What browsers were last told of the plugins.</summary>
        internal string lastInfos = "";

        /// <summary>The plugins being added, updated or removed (one thing at a time for each).</summary>
        internal readonly Dictionary<string, bool> busy = new(StringComparer.Ordinal);

        internal readonly plugins.Retained retained = new();

        /// <summary>The registry's last change the relay took in.</summary>
        internal ulong generation;

        /// <summary>The calls waiting for a working server's answer, and the plugins being added, updated or removed.
        /// </summary>
        internal int inFlight() => calls.Count + busy.Count;
    }

    internal static int compareSeq(ulong a, ulong b) => a < b ? -1 : a > b ? 1 : 0;

    /// <summary>What a browser's plugin.request is answered with when it is refused.</summary>
    internal static Dictionary<string, object?> responseError(string requestID, string e) =>
        obj(("type", "plugin.response"), ("requestId", requestID), ("error", e));

    /// <summary>What a browser's plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update or
    /// plugin.remove is answered with ("" when it was done).</summary>
    internal static Dictionary<string, object?> pluginResult(string requestID, string e)
    {
        var result = obj(("ok", true));
        if (e != "")
        {
            result = obj(("ok", false), ("error", e));
        }
        return obj(("type", "plugin.result"), ("requestId", requestID), ("result", result));
    }

    /// <summary>A string of a manifest ("" when it is not one).</summary>
    internal static string manifestString(plugins.Object? m, string key) => m?.Get(key).Value as string ?? "";

    /// <summary>The value of key of a value of a manifest that is an object.</summary>
    internal static (object? Value, bool Ok) child(object? v, string key) => v is plugins.Object o ? o.Get(key) : (null, false);

    /// <summary>The bytes of s in UTF-8: Go's len of a string.</summary>
    static int byteLen(string s) => Encoding.UTF8.GetByteCount(s);

    public sealed partial class Hub
    {
        readonly pluginHub pluginHub = new();

        internal static readonly bool pluginDaemonTaken =
            Daemon(static (h, d) => h.onPluginStatus(d), "plugin.status") &&
            Daemon(static (h, d) => h.onPluginDaemonMessage(d.Machine, d.Conn, d.Msg), "plugin.code.get", "plugin.response", "plugin.event");

        internal static readonly bool pluginClientTaken = Client(static (h, m) => h.onPluginClientMessage(m.Conn, m.Msg),
            "plugin.request", "plugin.enable", "plugin.setting", "plugin.shared", "plugin.install", "plugin.update", "plugin.remove");

        // ---- what browsers and gasho-daemons are told ----

        List<plugins.Entry> pluginEntries() => src.Plugins?.Entries() ?? [];

        /// <summary>A plugin installed, by its id; null for none (also for an id that is not a string, or without
        /// Sources.Plugins).</summary>
        internal plugins.Entry? pluginEntry(object? id)
        {
            if (str(id) is not { } s || src.Plugins is null)
            {
                return null;
            }
            return src.Plugins.Get(s);
        }

        /// <summary>The installed plugins, as browsers see them.</summary>
        json.RawMessage pluginInfos() => plugins.Infos(ctx, pluginEntries(), pluginDaemonStates);

        partial void pluginInfos(ref object? plugins) => plugins = pluginInfos();

        /// <summary>How the daemon part of e stands on each working server the relay knows.</summary>
        Dictionary<string, plugins.DaemonState> pluginDaemonStates(plugins.Entry e, bool enabled)
        {
            var output = new Dictionary<string, plugins.DaemonState>(order.Count, StringComparer.Ordinal);
            foreach (string id in order)
            {
                bool daemon = daemons.ContainsKey(id);
                plugins.DaemonStatus? status = pluginHub.status.TryGetValue(id, out var s) ? s : null;
                output[id] = plugins.DaemonStateOf(e, enabled, isTrue(get(machines.GetValueOrDefault(id), "connected")) && daemon, status);
            }
            return output;
        }

        /// <summary>What gasho-daemons are told to run.</summary>
        List<object?> pluginDaemonEntries() => plugins.DaemonEntries(ctx, pluginEntries());

        /// <summary>The kept events of daemon parts (retain), for a browser that connects.</summary>
        json.RawMessage pluginEvents() => pluginHub.retained.Events();

        partial void pluginEventsOf(ref object? events) => events = pluginEvents();

        /// <summary>Tells browsers of the plugins when what they see changed (a daemon part's state, a working server
        /// connected or gone).</summary>
        void pluginsToClients()
        {
            var infos = pluginInfos();
            string text = Encoding.UTF8.GetString(encode(infos));
            if (text == pluginHub.lastInfos)
            {
                return;
            }
            pluginHub.lastInfos = text;
            broadcast(obj(("type", "plugins"), ("plugins", infos)));
        }

        /// <summary>A plugin, its files, its state or its settings changed; browsers and gasho-daemons hear of it.
        /// </summary>
        void pluginsChanged()
        {
            forgetPluginEvents();
            closeTerminalsNotAllowed();
            pluginsToClients();
            var entries = pluginDaemonEntries();
            byte[] msg = encode(obj(("type", "plugins"), ("plugins", entries)));
            foreach (var d in daemonList())
            {
                sendBytes(d, msg);
            }
        }

        /// <summary>The registry read the plugins folder again (generation: its change, taken in once).</summary>
        partial void onPluginsChanged(ulong generation)
        {
            if (generation <= pluginHub.generation)
            {
                return;
            }
            pluginHub.generation = generation;
            pluginsChanged();
        }

        /// <summary>Tells a gasho-daemon said hello what to run.</summary>
        partial void onPluginDaemonReady(conn c)
        {
            var entries = pluginDaemonEntries();
            send(c, obj(("type", "plugins"), ("plugins", entries)));
            pluginsToClients();
        }

        /// <summary>A working server is gone. What it said of its plugins is forgotten, and the calls under way on it
        /// fail (in the order they were made).</summary>
        partial void onPluginDaemonClose(string id)
        {
            pluginHub.status.Remove(id);
            var gone = new List<pendingCall>();
            foreach (var (rid, c) in pluginHub.calls.ToArray())
            {
                if (c.machine == id)
                {
                    gone.Add(c);
                    pluginHub.calls.Remove(rid);
                }
            }
            gone.Sort((a, b) => compareSeq(a.seq, b.seq));
            foreach (var c in gone)
            {
                send(c.client, responseError(c.clientRequestID, "working server との接続が切れました。"));
            }
            pluginsToClients();
        }

        /// <summary>A browser's page is gone; its calls under way are forgotten.</summary>
        partial void onPluginClientClose(conn c)
        {
            foreach (var (id, call) in pluginHub.calls.ToArray())
            {
                if (call.client == c)
                {
                    pluginHub.calls.Remove(id);
                }
            }
        }

        partial void pluginsInFlight(ref long n) => n += pluginHub.inFlight();

        /// <summary>Records an operation (the operations log) and shows it to browsers.</summary>
        internal void audit(Dictionary<string, object?> @event)
        {
            kept("events", () => store.AddEvent(ctx, @event));
            broadcast(obj(("type", "event"), ("event", @event)));
        }

        // ---- gasho-daemons ----

        /// <summary>plugin.status: the head of its case is daemon.go's in Go.</summary>
        void onPluginStatus(DaemonMessage d)
        {
            // It says this whenever its plugins change; the browsers hear of the plugin API only when it changed.
            object? api = undefined;
            if (str(get(d.Msg, "api")) is { } a)
            {
                api = jsSlice(a, 20);
            }
            if (!jsEq(api, get(d.M, "pluginApi")))
            {
                set(d.M, "pluginApi", api);
                broadcastMachine(d.Machine);
            }
            onPluginDaemonMessage(d.Machine, d.Conn, d.Msg);
        }

        /// <summary>plugin.status, plugin.code.get, plugin.response and plugin.event from a gasho-daemon.</summary>
        void onPluginDaemonMessage(string machine, conn c, Dictionary<string, object?> msg)
        {
            switch (strOr(get(msg, "type")))
            {
                case "plugin.event":
                    onPluginEvent(machine, msg);
                    return;
                case "plugin.status":
                    if (plugins.ParseStatus(new json.RawMessage(encode(msg))) is { } status)
                    {
                        pluginHub.status[machine] = status;
                    }
                    pluginsToClients();
                    return;
                case "plugin.code.get":
                {
                    if (str(get(msg, "plugin")) is not { } plugin || str(get(msg, "hash")) is not { } hash)
                    {
                        return;
                    }
                    string? code = src.Plugins?.DaemonCode(plugin, hash);
                    if (code is null)
                    {
                        send(c, obj(("type", "plugin.code"), ("plugin", plugin), ("hash", hash), ("error", "このプラグインの版は、Gasho サーバーにもうありません。")));
                    }
                    else if (byteLen(code) > maxCodeBytes)
                    {
                        send(c, obj(("type", "plugin.code"), ("plugin", plugin), ("hash", hash), ("error", "daemon.js が大きすぎます。")));
                    }
                    else
                    {
                        send(c, obj(("type", "plugin.code"), ("plugin", plugin), ("hash", hash), ("code", code)));
                    }
                    return;
                }
                case "plugin.response":
                {
                    if (str(get(msg, "requestId")) is not { } rid)
                    {
                        return;
                    }
                    if (!pluginHub.calls.TryGetValue(rid, out var call) || call.machine != machine)
                    {
                        return;
                    }
                    pluginHub.calls.Remove(rid);
                    if (str(get(msg, "error")) is { } e)
                    {
                        send(call.client, obj(("type", "plugin.response"), ("requestId", call.clientRequestID), ("error", jsSlice(e, 2000))));
                        return;
                    }
                    send(call.client, obj(("type", "plugin.response"), ("requestId", call.clientRequestID), ("result", get(msg, "result"))));
                    return;
                }
            }
        }

        /// <summary>An event of a daemon part is passed on to every browser when the plugin is enabled, and kept when it
        /// asks for it (retain). Others are dropped (gasho-daemon checks them already).</summary>
        void onPluginEvent(string machine, Dictionary<string, object?> msg)
        {
            if (pluginEntry(get(msg, "plugin")) is not { Revision: { } revision } entry || revision.Manifest?.Has("daemon") != true)
            {
                return;
            }
            if (!plugins.Enabled(ctx, entry.ID))
            {
                return;
            }
            if (str(get(msg, "topic")) is not { } topic || topic == "" || jsLen(topic) > maxTopic || topic.Any(r => r < 0x20))
            {
                return;
            }
            object? data = get(msg, "data");
            if (!defined(data))
            {
                data = null;
            }
            if (encode(data).Length > maxEventBytes)
            {
                return;
            }
            var @event = obj(("plugin", entry.ID), ("machine", machine), ("topic", topic), ("data", data));
            broadcast(obj(("type", "plugin.event"), ("event", @event)));
            if (isTrue(get(msg, "retain")))
            {
                pluginHub.retained.Put(entry.ID, machine, topic, new json.RawMessage(encode(@event)), revision.Hash);
            }
        }

        /// <summary>Drops kept events that no longer stand: of a plugin removed, disabled, or replaced by a new version
        /// (whose daemon part sends its own from start).</summary>
        void forgetPluginEvents()
        {
            Exception? failed = null;
            pluginHub.retained.Delete((key, hash) =>
            {
                string id = strings.Cut(key, "\0").Before;
                if (pluginEntry(id) is not { Revision: { } revision } || revision.Hash != hash)
                {
                    return true;
                }
                bool enabled;
                try
                {
                    enabled = plugins.Enabled(ctx, id);
                }
                catch (Exception e)
                {
                    failed = e;
                    return false;
                }
                return !enabled;
            });
            if (failed is not null)
            {
                throw failed;
            }
        }

        // ---- browsers ----

        /// <summary>plugin.request, plugin.enable, plugin.setting, plugin.shared, plugin.install, plugin.update and
        /// plugin.remove of a browser.</summary>
        void onPluginClientMessage(conn c, Dictionary<string, object?> msg)
        {
            if (str(get(msg, "requestId")) is not { } rid || rid == "" || jsLen(rid) > 100)
            {
                return;
            }
            string t = strOr(get(msg, "type"));
            if (holding != "")
            {
                if (t == "plugin.request")
                {
                    send(c, responseError(rid, holding));
                }
                else
                {
                    send(c, pluginResult(rid, holding));
                }
                return;
            }
            switch (t)
            {
                case "plugin.request":
                    pluginCall(c, rid, msg);
                    return;
                case "plugin.install" or "plugin.update" or "plugin.remove":
                    pluginManage(c, rid, msg);
                    return;
            }
            send(c, pluginResult(rid, pluginCommand(c.device, msg)));
        }

        void pluginCall(conn c, string rid, Dictionary<string, object?> msg)
        {
            void reply(string e) => send(c, responseError(rid, e));
            if (pluginEntry(get(msg, "plugin")) is not { Revision: { } revision } entry)
            {
                reply(noPlugin);
                return;
            }
            var manifest = revision.Manifest;
            string name = manifestString(manifest, "name");
            if (!plugins.Enabled(ctx, entry.ID))
            {
                reply(name + " は無効になっています。");
                return;
            }
            if (manifest?.Has("daemon") != true)
            {
                reply(name + " には working server で動く部分がありません。");
                return;
            }
            object? method = get(msg, "method");
            object? spec = null;
            bool hasSpec = false;
            if (str(method) is { } m)
            {
                (spec, hasSpec) = child(manifest.Get("methods").Value, m);
            }
            if (!hasSpec)
            {
                reply($"{name} に {jsString(method)} という処理はありません。");
                return;
            }
            object? sessionID = get(msg, "sessionId");
            if (defined(sessionID) && (str(sessionID) is not { } s || s == "" || jsLen(s) > 100))
            {
                reply("セッションの指定が正しくありません。");
                return;
            }
            object? @params = get(msg, "params");
            if (defined(@params) && jsLen(Encoding.UTF8.GetString(encode(@params))) > maxParamsBytes)
            {
                reply($"引数が大きすぎます（{maxParamsBytes / 1024}KB まで）。");
                return;
            }
            string machine = strOr(get(msg, "machine"));
            if (!daemons.TryGetValue(machine, out var daemon))
            {
                reply("この working server はオフラインです。");
                return;
            }
            if (!pluginHub.status.TryGetValue(machine, out var status) || !plugins.Supports(status.API, manifestString(manifest, "api")))
            {
                reply(oldDaemon);
                return;
            }
            if (status.Plugins.TryGetValue(entry.ID, out var own) && own.State == "off")
            {
                reply("この working server の gasho-daemon は、プラグインを動かさない設定です（GASHO_PLUGINS）。");
                return;
            }
            string id = newID();
            ulong seconds = plugins.DefaultTimeoutSeconds;
            if (child(spec, "timeoutSeconds") is (json.Number n, true) && strconv.ParseUint(n.Value, 64) is ulong u)
            {
                seconds = u;
            }
            ulong timeoutMs = seconds * 1000;
            after(TimeSpan.FromMilliseconds(timeoutMs) + relayMargin, () => onPluginCallTimeout(id));
            pluginHub.calls[id] = new pendingCall { seq = nextSeq(), client = c, clientRequestID = rid, machine = machine };
            bool write = child(spec, "kind").Value is "write";
            if (write)
            {
                string summary = "";
                if (str(get(msg, "summary")) is { } said)
                {
                    summary = jsSlice(jsTrim(said), 300);
                }
                string what = summary;
                if (what == "")
                {
                    what = jsString(method);
                }
                object? session = sessionID;
                if (!defined(session))
                {
                    session = "";
                }
                var @event = obj(
                    ("machine", machine), ("sessionId", session), ("event", "Gasho:plugin.call"), ("at", now()),
                    ("summary", $"{name}：{what} (by {c.device} via {entry.ID})"));
                audit(@event);
            }
            object? writeFlag = undefined;
            if (write)
            {
                writeFlag = true;
            }
            send(daemon, obj(("type", "plugin.request"), ("requestId", id), ("plugin", entry.ID), ("sessionId", sessionID),
                ("method", method), ("params", @params), ("timeoutMs", timeoutMs), ("write", writeFlag)));
        }

        void onPluginCallTimeout(string id)
        {
            if (pluginHub.calls.Remove(id, out var c))
            {
                send(c.client, responseError(c.clientRequestID, "working server から応答がありません。"));
            }
        }

        /// <summary>plugin.enable, plugin.setting and plugin.shared: the answer ("" when it was done).</summary>
        string pluginCommand(string device, Dictionary<string, object?> cmd)
        {
            if (pluginEntry(get(cmd, "plugin")) is not { } entry)
            {
                return noPlugin;
            }
            var manifest = entry.Revision?.Manifest;
            string name = entry.Name();
            switch (strOr(get(cmd, "type")))
            {
                case "plugin.enable":
                {
                    if (get(cmd, "enabled") is not bool enabled)
                    {
                        return "有効か無効かの指定が正しくありません。";
                    }
                    plugins.SetEnabled(ctx, entry.ID, enabled);
                    string state = "off";
                    if (enabled)
                    {
                        state = "on";
                    }
                    audit(plugins.ManageEvent("Gasho:plugin.enable", name + " [" + state + "]", device));
                    if (enabled && manifest?.Has("theme") == true)
                    {
                        foreach (var e in plugins.DisableOtherThemes(ctx, pluginEntries(), entry.ID, name, device))
                        {
                            audit(e);
                        }
                    }
                    break;
                }
                case "plugin.setting":
                {
                    object? spec = null;
                    bool hasSpec = false;
                    string? key = str(get(cmd, "key"));
                    if (key is not null)
                    {
                        (spec, hasSpec) = child(manifest?.Get("settings").Value, key);
                    }
                    if (!hasSpec)
                    {
                        return "この設定はありません。";
                    }
                    if (child(spec, "scope").Value is not "server")
                    {
                        return "この設定は、ブラウザーごとの設定です。";
                    }
                    object? value = get(cmd, "value");
                    bool present = defined(value);
                    string text = "null";
                    object? @checked = null;
                    if (present)
                    {
                        text = Encoding.UTF8.GetString(encode(value));
                        // As package plugins reads JSON (json.Number, plugins.Object), to check it against the manifest.
                        try
                        {
                            @checked = plugins.Decode(Encoding.UTF8.GetBytes(text));
                        }
                        catch (json.Error)
                        {
                        }
                    }
                    string wrong = plugins.SettingProblem(spec, @checked, present);
                    if (wrong != "")
                    {
                        return wrong;
                    }
                    plugins.SetSetting(ctx, entry.ID, key!, text);
                    object? label = child(spec, "label").Value;
                    string summary = $"{name}：{strOr(label)} = {jsSlice(text, 100)}";
                    audit(plugins.ManageEvent("Gasho:plugin.setting", summary, device));
                    break;
                }
                case "plugin.shared":
                {
                    string wrong = saveShared(entry.ID, get(cmd, "key"), get(cmd, "value"));
                    if (wrong != "")
                    {
                        return wrong;
                    }
                    headingsFromPlugin(entry.ID, strOr(get(cmd, "key")));
                    // Only browsers read them, and they go to every browser before this answer does: a web part that
                    // waits for the answer already has the value. Not in the operations log: a web part writes them as
                    // the person drags.
                    pluginsToClients();
                    return "";
                }
                default:
                    return "不明な命令です。";
            }
            pluginsChanged();
            return "";
        }

        /// <summary>Saves a JSON value of a plugin's web part (useSharedState), or says why it cannot.</summary>
        string saveShared(string id, object? key, object? value)
        {
            if (str(key) is not { } k || k == "" || jsLen(k) > maxSharedKey)
            {
                return $"キーは{maxSharedKey}文字までの文字列にしてください。";
            }
            if (!defined(value))
            {
                return "値を JSON にできません。";
            }
            byte[] text = encode(value);
            if (text.Length > maxSharedBytes)
            {
                return $"値が大きすぎます（{maxSharedBytes / 1024}KB まで）。";
            }
            var others = plugins.Shared(ctx, id);
            long total = byteLen(k) + text.Length;
            foreach (string other in others.Keys())
            {
                if (other == k)
                {
                    continue;
                }
                total += byteLen(other) + encode(others.Get(other).Value).Length;
            }
            if (total > maxSharedTotal)
            {
                return $"このプラグインが保存する値が、合わせて{maxSharedTotal / 1024}KB を超えます。";
            }
            plugins.SetShared(ctx, id, k, Encoding.UTF8.GetString(text));
            return "";
        }

        /// <summary>Adds a plugin from the catalog, updates one to the catalog's version, or removes one: in a task of
        /// its own, as it may take a while (the download); what it records and its answer come back as events.</summary>
        void pluginManage(conn c, string rid, Dictionary<string, object?> cmd)
        {
            if (str(get(cmd, "plugin")) is not { } id || !Gasho.Hub.Catalog.catalog.IsID(id) || src.PluginManager is null)
            {
                send(c, pluginResult(rid, noPlugin));
                return;
            }
            if (pluginHub.busy.GetValueOrDefault(id))
            {
                send(c, pluginResult(rid, "このプラグインは、ほかの操作の途中です。終わってから、もう一度試してください。"));
                return;
            }
            pluginHub.busy[id] = true;
            string kind = strOr(get(cmd, "type")), device = c.device;
            var manager = src.PluginManager;
            _ = Task.Run(async () =>
            {
                plugins.Audit audit = @event => enqueue(() => this.audit(@event));
                string answer = "";
                try
                {
                    await manager.Manage(ctx, kind, id, device, audit, CancellationToken.None).ConfigureAwait(false);
                }
                catch (Exception e)
                {
                    answer = e.Message;
                }
                // What the registry read again is taken in before the answer goes.
                ulong generation = manager.Registry!.Generation();
                enqueue(() => onPluginsChanged(generation));
                enqueue(() =>
                {
                    pluginHub.busy.Remove(id);
                    send(c, pluginResult(rid, answer));
                });
            });
        }
    }
}
