// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for browsers (/ws/client), as go/internal/relay/client.go: what a browser is given as it connects
// (the snapshot), a message from one (looked up in the registration table, Table.cs), its connection closed, and the
// devices revoked.
//
// The skeleton is 4rtofl/Gasho.Hub#221's, the types of message client.go takes 4rtofl/Gasho.Hub#208's (transcript.watch
// is in Watch.cs). The other features register their own (beta.set, usage.get, server.channel.set, heading.*,
// worktree.place, sidebarItems.set, terminal.*, plugin.*) and fill in the partial methods; a type no feature registered
// is a command relayed to a working server when it is one (clientCommand, Go's default case: account.* and
// automation.* among them).

namespace Gasho.Hub.Relay;

using System.Text;
using Gasho.Hub.Json;
using Gasho.Hub.Store;
using Gasho.Hub.Version;

public static partial class relay
{
    internal const string noAnswer = "working server から応答がありません。";

    internal static Dictionary<string, object?> failed(string e) => new() { ["ok"] = false, ["error"] = e };

    internal static Dictionary<string, object?> succeeded() => new() { ["ok"] = true };

    /// <summary>The commands relayed to working servers.</summary>
    internal static readonly string[] commandTypes =
    [
        "session.launch", "session.input", "session.cancelInput", "session.interrupt", "session.stopTask", "session.rename", "session.pin",
        "session.fork", "session.remove", "session.history", "session.skills", "session.resume", "session.wake", "session.end",
        "permission.answer", "folder.create", "repo.clone", "repo.register", "repo.unregister", "repo.cloneable", "file.write",
        "worktree.remove", "daemon.update", "account.login.start", "account.login.code", "account.login.cancel",
        "account.logout", "account.default.set", "account.api.add", "automation.set", "automation.runs", "automation.create",
        "automation.edit", "automation.remove", "automation.run", "automation.chat",
        "screen.grant", "screen.revoke",
    ];

    internal enum requestKind
    {
        transcript,
        graph,
        dir,
        file,
    }

    /// <summary>A browser's request to a working server waiting for its answer. machine and sessionID are as the browser
    /// sent them (null when absent); repo and path are undefined when not part of it.</summary>
    internal sealed class pendingRequest
    {
        internal ulong seq;
        internal requestKind kind;
        internal required conn client;
        internal object? machine;
        internal object? sessionID;
        internal object? repo;
        internal object? path;
    }

    /// <summary>A command relayed to a working server waiting for its result.</summary>
    internal sealed class pendingCommand
    {
        internal ulong seq;
        internal required conn client;
        internal object? clientRequestID;
        internal object? machine;

        /// <summary>The command's type.</summary>
        internal string kind = "";

        /// <summary>What the command carried that its answer must not tell back (account.api.add's key), or "". It is
        /// held in memory only, until the answer or the time-out.</summary>
        internal string secret = "";
    }

    /// <summary>Whether a page is on screen, and when it was last heard from.</summary>
    internal sealed class pagePresence
    {
        internal bool visible;
        internal long at;
    }

    /// <summary>launch.defaults: the effort and model every launch of Claude Code starts with.</summary>
    internal static Dictionary<string, object?> launchDefaults(string effort, string model)
    {
        var m = new Dictionary<string, object?> { ["type"] = "launch.defaults" };
        if (effort != "")
        {
            m["effort"] = effort;
        }
        if (model != "")
        {
            m["model"] = model;
        }
        return m;
    }

    internal static bool validAgentDefault(string field, object? v) => field == "effort" ? isAgentEffort(v) : isAgentModel(v);

    /// <summary>The kinds of notification of a list, in notifyKinds' order, each once; Ok is false when the list holds
    /// anything else.</summary>
    internal static (List<string> Kinds, bool Ok) checkKinds(List<object?>? list)
    {
        list ??= [];
        var kinds = new List<string>();
        foreach (string k in notifyKinds)
        {
            if (list.Contains(k))
            {
                kinds.Add(k);
            }
        }
        return (kinds, !list.Any(x => !oneOf(x, notifyKinds)));
    }

    /// <summary>How long a command waits for its working server's result.</summary>
    internal static TimeSpan commandTimeout(string t) => t switch
    {
        "session.launch" or "session.resume" => launchTimeout,
        // A Reaction is made, run or has its conversation started again with a session gasho-daemon launches; removing
        // one ends its conversation's session.
        "automation.create" or "automation.run" or "automation.chat" => launchTimeout,
        "automation.remove" => removeTimeout,
        "session.input" => inputTimeout,
        "session.interrupt" or "session.stopTask" => stopTimeout,
        "session.rename" => renameTimeout,
        "session.fork" => forkTimeout,
        "session.remove" or "session.end" => removeTimeout,
        "repo.clone" => cloneTimeout,
        "repo.cloneable" => cloneableTimeout,
        "worktree.remove" => worktreeRemoveTimeout,
        "account.login.start" or "account.login.cancel" or "account.logout" or "account.api.add" => accountTimeout,
        "account.login.code" => loginCodeTimeout,
        "account.default.set" => defaultAccountTimeout,
        _ => requestTimeout,
    };

    /// <summary>undefined for null: what the browser did not send is left out of the answer.</summary>
    internal static object? nullUndefined(object? v) => v is null ? undefined : v;

    public sealed partial class Hub
    {
        /// <summary>The browsers' requests to working servers waiting for their answer, by the id they were sent with.
        /// </summary>
        internal readonly Dictionary<string, pendingRequest> pending = new(StringComparer.Ordinal);

        /// <summary>The commands relayed to working servers waiting for their result, by the id they were sent with.
        /// </summary>
        internal readonly Dictionary<string, pendingCommand> commands = new(StringComparer.Ordinal);

        /// <summary>What each page last said of being on screen (presence).</summary>
        internal readonly Dictionary<conn, pagePresence> presence = [];

        void onClientConnect(conn c)
        {
            kept("devices", () => store.TouchDevice(ctx, c.device, now()));
            var notifications = store.RecentNotifications(ctx, 100);
            var events = store.RecentEvents(ctx, recentEvents);
            withToolHooks(ref events);
            List<object?> operations;
            object? sentAt = undefined;
            if (c.latestOperations)
            {
                operations = store.LatestOperations(ctx);
                sentAt = store.SentTimes(ctx, now());
            }
            else
            {
                operations = store.RecentOperations(ctx, now());
            }
            object? plugins = undefined, pluginEvents = undefined, beta = undefined;
            object? usage = new Dictionary<string, object?>(StringComparer.Ordinal);
            pluginInfos(ref plugins);
            pluginEventsOf(ref pluginEvents);
            var server = serverInfo();
            object? push = pushInfo(c.device);
            defaultUsage(ref usage);
            betaInfo(c, ref beta);
            send(c, obj(
                ("type", "snapshot"),
                ("machines", machineList()),
                ("notifications", notifications),
                ("events", events),
                ("operations", operations),
                ("sentAt", sentAt),
                ("plugins", plugins),
                ("pluginEvents", pluginEvents),
                ("catalog", catalog()),
                ("latest", latest()),
                ("server", server),
                ("push", push),
                ("heartbeat", true),
                ("memory", memory),
                ("usage", usage),
                ("beta", beta),
                ("senju", senjuSnapshot())));
            clients.Add(c);
        }

        /// <summary>How many sessions (of those Gasho shows) wait for a confirmation: the app icon's badge.</summary>
        internal int waitingCount()
        {
            int n = 0;
            foreach (string id in order)
            {
                var m = machines[id];
                if (!isTrue(m.GetValueOrDefault("connected")))
                {
                    continue;
                }
                foreach (var s in array(m.GetValueOrDefault("sessions")) ?? [])
                {
                    if (truthy(get(s, "managed")) && strOr(get(s, "status")) == "waiting")
                    {
                        n++;
                    }
                }
            }
            return n;
        }

        /// <summary>Whether a page of this browser is on screen now: it is sent no Web Push meanwhile.</summary>
        internal bool onScreen(string device)
        {
            long t = now();
            foreach (var (c, p) in presence)
            {
                if (p.visible && t - p.at < presenceTTL && c.device == device && isClient(c))
                {
                    return true;
                }
            }
            return false;
        }

        /// <summary>The Gasho server itself for a browser (snapshot.server, server): what Sources.Server gives, with the
        /// defaults and what the relay keeps.</summary>
        internal Dictionary<string, object?> serverInfo()
        {
            var info = serverSource();
            string agent = store.GetMeta(ctx, defaultAgentKey) ?? "";
            if (!agentKinds.Contains(agent))
            {
                agent = "claude";
            }
            info["defaultAgent"] = agent;
            if (defaultEffort() is { Length: > 0 } effort)
            {
                info["defaultEffort"] = effort;
            }
            if (defaultModel() is { Length: > 0 } model)
            {
                info["defaultModel"] = model;
            }
            info["homeNotificationKinds"] = homeKinds();
            serverInfoHeadings(info);
            serverInfoSidebarItems(info);
            serverInfoChannel(info);
            // Always there, so that a screen can tell a Gasho server that keeps them.
            info["agentDefaults"] = agentDefaults();
            if (writes.info() is { } failing)
            {
                info["dbWriteFailed"] = failing;
            }
            return info;
        }

        /// <summary>What a new session of each agent that lists its models starts with (AgentDefaults); an agent with
        /// none is left out.</summary>
        internal Dictionary<string, object?> agentDefaults()
        {
            var all = new Dictionary<string, object?>(StringComparer.Ordinal);
            foreach (var (agent, keys) in agentDefaultKeys)
            {
                var d = new Dictionary<string, object?>(StringComparer.Ordinal);
                foreach (var (field, key) in keys)
                {
                    if (store.GetMeta(ctx, key) is { Length: > 0 } v && validAgentDefault(field, v))
                    {
                        d[field] = v;
                    }
                }
                if (d.Count > 0)
                {
                    all[agent] = d;
                }
            }
            return all;
        }

        void sendAgentDefaults()
        {
            var msg = new Dictionary<string, object?> { ["type"] = "agent.defaults", ["defaults"] = agentDefaults() };
            foreach (var d in daemonList())
            {
                send(d, msg);
            }
        }

        /// <summary>The model every launch of Claude Code starts with; "" for Claude Code's own ("default" is not kept).
        /// </summary>
        internal string defaultModel()
        {
            string m = store.GetMeta(ctx, defaultModelKey) ?? "";
            return m == "default" || !models.Contains(m) ? "" : m;
        }

        /// <summary>The kinds of notification the screens show on their home: all until they are changed. Every kind is
        /// still made and kept; this decides only what the home lists and counts.</summary>
        internal List<string> homeKinds()
        {
            if (store.GetMeta(ctx, homeKindsKey) is not { } kept || !json.TryUnmarshal(Encoding.UTF8.GetBytes(kept), out var v) || v is not (null or List<object?>))
            {
                return [.. notifyKinds];
            }
            return checkKinds(v as List<object?>).Kinds;
        }

        /// <summary>The effort level every launch of Claude Code starts with; "" for none.</summary>
        internal string defaultEffort()
        {
            string e = store.GetMeta(ctx, defaultEffortKey) ?? "";
            return isEffort(e) ? e : "";
        }

        void sendLaunchDefaults()
        {
            var msg = launchDefaults(defaultEffort(), defaultModel());
            foreach (var d in daemonList())
            {
                send(d, msg);
            }
        }

        partial void broadcastServer()
        {
            var info = serverInfo();
            broadcast(new Dictionary<string, object?> { ["type"] = "server", ["server"] = info });
        }

        internal void serverResult(conn c, object? requestID, object? result) =>
            send(c, new Dictionary<string, object?> { ["type"] = "server.result", ["requestId"] = requestID, ["result"] = result });

        partial void commandsInFlight(ref long n) => n += commands.Count;

        void onClientMessage(conn c, Dictionary<string, object?> msg)
        {
            if (!isClient(c))
            {
                return;
            }
            if (presence.TryGetValue(c, out var p))
            {
                p.at = now();
            }
            string t = strOr(msg.GetValueOrDefault("type"));
            noteInput(t);
            if (clientTable is not null && clientTable.TryGetValue(t, out var f))
            {
                f(this, new ClientMessage(c, t, msg));
            }
            else
            {
                clientCommand(new ClientMessage(c, t, msg));
            }
        }

        // ---- the types of message client.go takes ----

        internal static readonly bool clientTaken =
            Client(static (h, m) => h.send(m.Conn, new Dictionary<string, object?> { ["type"] = "pong" }), "ping") &&
            Client(static (h, m) => h.presence[m.Conn] = new pagePresence { visible = isTrue(m.Msg.GetValueOrDefault("visible")), at = now() }, "presence") &&
            Client(static (h, m) => h.onFeatures(m), "features") &&
            Client(static (h, m) => h.onMachineGet(m), "machine.get") &&
            Client(static (h, m) => h.onPush(m), "push.subscribe", "push.unsubscribe") &&
            Client(static (h, m) => h.transcriptGet(m.Conn, m.Msg), "transcript.get") &&
            Client(static (h, m) => h.gitGraphGet(m.Conn, m.Msg), "git.graph.get") &&
            Client(static (h, m) => h.fileGet(m.Conn, m.Type, m.Msg), "dir.get", "file.get") &&
            Client(static (h, m) => h.onNotificationRead(m), "notification.read") &&
            Client(static (h, m) => h.onLatestCheck(), "latest.check") &&
            Client(static (h, m) => h.onTokenDaysGet(m), "token.days.get") &&
            Client(static (h, m) => h.onHubUpdate(m), "hub.update") &&
            Client(static (h, m) => h.onDefaultAgentSet(m), "defaultAgent.set") &&
            Client(static (h, m) => h.onHomeKindsSet(m), "homeNotificationKinds.set") &&
            Client(static (h, m) => h.onDefaultEffortSet(m), "defaultEffort.set") &&
            Client(static (h, m) => h.onDefaultModelSet(m), "defaultModel.set") &&
            Client(static (h, m) => h.onAgentDefaultSet(m), "agentDefault.set") &&
            Client(static (h, m) => h.onWorktreeNameSet(m), "worktree.name") &&
            Client(static (h, m) => h.onCatalogGet(m), "plugin.catalog.get");

        void onFeatures(ClientMessage m)
        {
            m.Conn.sessionDiffs = array(get(m.Msg, "features"))?.Contains("machine.sessions") ?? false;
            betaSaid(m.Conn, m.Msg);
        }

        void onMachineGet(ClientMessage m)
        {
            if (machines.TryGetValue(strOr(get(m.Msg, "machine")), out var machine))
            {
                send(m.Conn, new Dictionary<string, object?> { ["type"] = "machine", ["machine"] = machine });
            }
        }

        void onPush(ClientMessage m)
        {
            var c = m.Conn;
            if (m.Type == "push.subscribe" && src.PushSubscribe is { } subscribe)
            {
                subscribe(ctx, c.device, orNull(get(m.Msg, "subscription")), orNull(get(m.Msg, "kinds")));
            }
            else if (m.Type == "push.unsubscribe" && src.PushUnsubscribe is { } unsubscribe)
            {
                unsubscribe(ctx, c.device, orNull(get(m.Msg, "endpoint")));
            }
            // Every page of this browser shows its subscriptions; an invalid one is answered too, unchanged.
            var @out = encode(new Dictionary<string, object?> { ["type"] = "push", ["push"] = pushInfo(c.device) });
            foreach (var x in clients)
            {
                if (x.device == c.device)
                {
                    sendBytes(x, @out);
                }
            }
        }

        void onNotificationRead(ClientMessage m)
        {
            if (array(get(m.Msg, "ids")) is not { } list)
            {
                return;
            }
            var ids = new List<string>(list.Count);
            foreach (var id in list)
            {
                if (str(id) is not { } s)
                {
                    return;
                }
                ids.Add(s);
            }
            // Marking what was not kept changes nothing, and works on a full disk: only a failure tells how writes go.
            try
            {
                store.MarkRead(ctx, ids);
            }
            catch (Exception e)
            {
                keptWrite("notifications", e);
            }
            broadcast(new Dictionary<string, object?> { ["type"] = "notification.read", ["ids"] = ids });
        }

        void onLatestCheck()
        {
            if (src.LatestCheck is { } check)
            {
                _ = Task.Run(check);
            }
        }

        void onTokenDaysGet(ClientMessage m)
        {
            var days = store.TokenDays(ctx, now());
            bool reported = tellTokenDays.Count > 0 || days.Count > 0;
            send(m.Conn, new Dictionary<string, object?> { ["type"] = "token.days", ["days"] = days, ["reported"] = reported });
        }

        void onHubUpdate(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            string to = strOr(get(m.Msg, "version"));
            var result = update(to);
            if (isTrue(result.GetValueOrDefault("ok")))
            {
                // The operations log: which version the Gasho server went to, and who asked.
                var @event = new Dictionary<string, object?>
                {
                    ["machine"] = "",
                    ["sessionId"] = "",
                    ["event"] = "Gasho:hub.update",
                    ["at"] = now(),
                    ["summary"] = $"Gasho サーバー {version.Version} → {to} (by {m.Conn.device})",
                };
                kept("events", () => store.AddEvent(ctx, @event));
                broadcast(new Dictionary<string, object?> { ["type"] = "event", ["event"] = @event });
            }
            serverResult(m.Conn, rid, result);
        }

        void onDefaultAgentSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            if (str(get(m.Msg, "agent")) is not { } agent || !agentKinds.Contains(agent))
            {
                serverResult(m.Conn, rid, failed("エージェントの指定が正しくありません。"));
                return;
            }
            store.SetMeta(ctx, defaultAgentKey, agent);
            broadcastServer();
            serverResult(m.Conn, rid, succeeded());
        }

        void onHomeKindsSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            var list = array(get(m.Msg, "kinds"));
            var (kinds, known) = checkKinds(list);
            if (list is null || !known)
            {
                serverResult(m.Conn, rid, failed("通知の種類の指定が正しくありません。"));
                return;
            }
            store.SetMeta(ctx, homeKindsKey, Encoding.UTF8.GetString(json.Marshal(kinds)));
            broadcastServer();
            serverResult(m.Conn, rid, succeeded());
        }

        void onDefaultEffortSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            var effort = get(m.Msg, "effort");
            if (defined(effort) && !isEffort(effort))
            {
                serverResult(m.Conn, rid, failed("Effort の指定が正しくありません。"));
                return;
            }
            store.SetMeta(ctx, defaultEffortKey, strOr(effort));
            broadcastServer();
            sendLaunchDefaults();
            serverResult(m.Conn, rid, succeeded());
        }

        void onDefaultModelSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            var model = get(m.Msg, "model");
            if (defined(model) && !isModel(model))
            {
                serverResult(m.Conn, rid, failed("モデルの指定が正しくありません。"));
                return;
            }
            string kept = strOr(model);
            if (kept == "default")
            {
                kept = "";
            }
            store.SetMeta(ctx, defaultModelKey, kept);
            broadcastServer();
            sendLaunchDefaults();
            serverResult(m.Conn, rid, succeeded());
        }

        void onAgentDefaultSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            if (!agentDefaultKeys.TryGetValue(strOr(get(m.Msg, "agent")), out var keys))
            {
                serverResult(m.Conn, rid, failed("エージェントの指定が正しくありません。"));
                return;
            }
            string field = strOr(get(m.Msg, "field"));
            if (!keys.TryGetValue(field, out var key))
            {
                serverResult(m.Conn, rid, failed("既定の項目の指定が正しくありません。"));
                return;
            }
            // Any model or effort level the agent may name: which ones an agent offers differs between working servers.
            var value = get(m.Msg, "value");
            if (defined(value) && !validAgentDefault(field, value))
            {
                serverResult(m.Conn, rid, failed(field == "effort" ? "Effort の指定が正しくありません。" : "モデルの指定が正しくありません。"));
                return;
            }
            store.SetMeta(ctx, key, strOr(value));
            broadcastServer();
            sendAgentDefaults();
            serverResult(m.Conn, rid, succeeded());
        }

        void onWorktreeNameSet(ClientMessage m)
        {
            if (m.RequestID() is not { } rid)
            {
                return;
            }
            if (str(get(m.Msg, "machine")) is not { } machine || !machines.ContainsKey(machine))
            {
                serverResult(m.Conn, rid, failed("working server が見つかりません。"));
                return;
            }
            serverResult(m.Conn, rid, nameWorktree(machine, get(m.Msg, "path"), get(m.Msg, "name")));
        }

        void onCatalogGet(ClientMessage m)
        {
            // Every browser hears of the catalog read again (plugin.catalog).
            if (src.CatalogRead is { } read)
            {
                bool refresh = isTrue(get(m.Msg, "refresh"));
                _ = Task.Run(() => read(refresh));
            }
        }

        /// <summary>A message of a type no feature registered: a command relayed to a working server, when it is one (Go's
        /// default case).</summary>
        void clientCommand(ClientMessage m)
        {
            if (!commandTypes.Contains(m.Type))
            {
                return;
            }
            var cmd = clone(m.Msg);
            object? clientRequestID = orNull(get(cmd, "requestId")), machine = orNull(get(cmd, "machine"));
            cmd.Remove("requestId");
            cmd.Remove("machine");
            relayCommand(m.Conn, clientRequestID, machine, cmd);
        }

        internal void transcriptGet(conn c, Dictionary<string, object?> msg)
        {
            object? machine = get(msg, "machine"), sessionID = get(msg, "sessionId");
            void reply(string e) => send(c, obj(("type", "transcript.page"), ("machine", machine), ("sessionId", sessionID),
                ("entries", new List<object?>()), ("start", 0), ("total", 0), ("error", e)));
            var before = get(msg, "before");
            bool beforeOK = true;
            if (defined(before))
            {
                beforeOK = safeInteger(before) is >= 0;
            }
            if (safeInteger(get(msg, "limit")) is not { } limit || !beforeOK)
            {
                reply("読む範囲の指定が正しくありません。");
                return;
            }
            if (str(machine) is not { } machineID || !daemons.TryGetValue(machineID, out var daemon))
            {
                reply("working server がオフラインです。");
                return;
            }
            string rid = request(new pendingRequest
            {
                kind = requestKind.transcript,
                client = c,
                machine = orNull(machine),
                sessionID = orNull(sessionID),
                repo = undefined,
                path = undefined,
            });
            // turns: the page carries the list of the conversation's turns (the paged session screen,
            // docs/session-paging.md).
            object? turns = isTrue(get(msg, "turns")) ? true : undefined;
            send(daemon, obj(("type", "transcript.get"), ("requestId", rid), ("sessionId", sessionID), ("before", before),
                ("limit", Math.Min(Math.Max(limit, 1), 500)), ("turns", turns)));
        }

        internal void gitGraphGet(conn c, Dictionary<string, object?> msg)
        {
            object? machine = get(msg, "machine"), sessionID = get(msg, "sessionId"), repo = get(msg, "repo");
            void reply(string e) => send(c, obj(("type", "git.graph"), ("machine", machine), ("sessionId", sessionID), ("repo", repo), ("error", e)));
            if (defined(repo) && (str(repo) is not { } r || r == "" || jsLen(r) > 500))
            {
                reply("リポジトリの指定が正しくありません。");
                return;
            }
            if (str(machine) is not { } machineID || !daemons.TryGetValue(machineID, out var daemon))
            {
                reply("この working server はオフラインです。");
                return;
            }
            string rid = request(new pendingRequest
            {
                kind = requestKind.graph,
                client = c,
                machine = orNull(machine),
                sessionID = orNull(sessionID),
                repo = repo,
                path = undefined,
            });
            send(daemon, obj(("type", "git.graph.get"), ("requestId", rid), ("sessionId", sessionID), ("repo", repo)));
        }

        internal void fileGet(conn c, string t, Dictionary<string, object?> msg)
        {
            string kind = t.EndsWith(".get", StringComparison.Ordinal) ? t[..^4] : t;
            // Not answered at all when the path is not a string: there is nothing to answer for.
            var path = get(msg, "path");
            if (str(path) is null)
            {
                return;
            }
            object? machine = get(msg, "machine"), sessionID = get(msg, "sessionId");
            void fail(string e) => send(c, obj(("type", kind), ("machine", machine), ("sessionId", sessionID), ("path", path), ("error", e)));
            if (filePathError(path, kind == "file") is { Length: > 0 } wrong)
            {
                fail(wrong);
                return;
            }
            if (str(machine) is not { } machineID || !daemons.TryGetValue(machineID, out var daemon))
            {
                fail("この working server はオフラインです。");
                return;
            }
            if (!versionAtLeast(strOr(get(machines.GetValueOrDefault(machineID), "daemonVersion")), filesSince[0], filesSince[1]))
            {
                fail(filesTooOld);
                return;
            }
            string rid = request(new pendingRequest
            {
                kind = kind == "file" ? requestKind.file : requestKind.dir,
                client = c,
                machine = orNull(machine),
                sessionID = orNull(sessionID),
                repo = undefined,
                path = path,
            });
            send(daemon, obj(("type", t), ("requestId", rid), ("sessionId", sessionID), ("path", path)));
        }

        /// <summary>Keeps a request to a working server until it is answered, or for requestTimeout: its id.</summary>
        internal string request(pendingRequest r)
        {
            string rid = newID();
            r.seq = nextSeq();
            pending[rid] = r;
            after(requestTimeout, () =>
            {
                if (pending.GetValueOrDefault(rid) == r)
                {
                    pending.Remove(rid);
                    failRequest(r, noAnswer);
                }
            });
            return rid;
        }

        /// <summary>Checks a browser's command and relays it to its working server, which answers with command.result.
        /// </summary>
        internal void relayCommand(conn c, object? clientRequestID, object? machine, Dictionary<string, object?> cmd)
        {
            void reply(object? result) => send(c, obj(("type", "command.result"), ("requestId", nullUndefined(clientRequestID)),
                ("machine", nullUndefined(machine)), ("result", result)));
            string t = strOr(cmd.GetValueOrDefault("type"));
            // A listing changes nothing: it goes on while an update waits.
            bool listing = t is "session.history" or "session.skills" or "automation.runs" or "repo.cloneable";
            if (holding != "" && !listing)
            {
                reply(failed(holding));
                return;
            }
            string? machineID = str(machine);
            bool hasMachine = machineID is not null;
            machineID ??= "";
            string invalid = validateCommand(cmd);
            if (invalid == "")
            {
                invalid = unsupported(machineID, hasMachine, cmd);
            }
            if (invalid != "")
            {
                reply(failed(invalid));
                return;
            }
            // Every launch of Claude Code from Gasho starts with the default effort level and model. The other agents
            // start with their own defaults (agent.defaults), which gasho-daemon applies.
            if (strOr(cmd.GetValueOrDefault("agent")) is var agent && t == "session.launch" && (agent == "" || agent == "claude"))
            {
                string effort = defaultEffort(), model = defaultModel();
                if (!cmd.ContainsKey("effort") && effort != "")
                {
                    cmd["effort"] = effort;
                }
                bool pro = hasMachine && strOr(get(machines.GetValueOrDefault(machineID), "claudeSubscriptionType")) == "pro";
                if (!cmd.ContainsKey("model") && model != "" && (model != "fable" || !pro))
                {
                    cmd["model"] = model;
                }
            }
            if (!hasMachine || !daemons.TryGetValue(machineID, out var daemon))
            {
                reply(failed("この working server はオフラインです。"));
                return;
            }
            // Audit trail of what browsers asked working servers to do (a listing changes nothing).
            if (!listing)
            {
                var sessionID = get(cmd, "sessionId");
                if (!defined(sessionID))
                {
                    sessionID = "";
                }
                var @event = new Dictionary<string, object?>
                {
                    ["machine"] = machineID,
                    ["sessionId"] = sessionID,
                    ["event"] = "Gasho:" + t,
                    ["at"] = now(),
                    ["summary"] = summaryOf(machineID, cmd) + " (by " + c.device + ")",
                };
                kept("events", () => store.AddEvent(ctx, @event));
                broadcast(new Dictionary<string, object?> { ["type"] = "event", ["event"] = @event });
            }
            recordScreenOperation(daemon, machineID, cmd);
            string rid = newID();
            var pc = new pendingCommand { seq = nextSeq(), client = c, clientRequestID = clientRequestID, machine = machine, kind = t };
            var @out = clone(cmd);
            if (t == "account.api.add")
            {
                // The key goes to gasho-daemon and nowhere else: it is kept only while the answer is awaited, to take it
                // out of the answer should gasho-daemon tell it back (4rtofl/Gasho.Epic#777).
                @out = apiAddCommand(cmd);
                pc.secret = strOr(cmd.GetValueOrDefault("key"));
            }
            commands[rid] = pc;
            after(commandTimeout(t), () =>
            {
                if (commands.GetValueOrDefault(rid) == pc)
                {
                    commands.Remove(rid);
                    send(pc.client, obj(("type", "command.result"), ("requestId", nullUndefined(pc.clientRequestID)),
                        ("machine", nullUndefined(pc.machine)), ("result", failed(noAnswer))));
                }
            });
            @out["requestId"] = rid;
            send(daemon, @out);
        }

        // ---- helpers ----

        /// <summary>A session of a working server, as it last told it; undefined when there is none.</summary>
        internal object? session(string machine, object? sessionID)
        {
            if (!defined(sessionID))
            {
                return undefined;
            }
            foreach (var s in array(get(machines.GetValueOrDefault(machine), "sessions")) ?? [])
            {
                if (jsEq(get(s, "sessionId"), sessionID))
                {
                    return s;
                }
            }
            return undefined;
        }

        internal List<object?> sessions(string machine) => array(get(machines.GetValueOrDefault(machine), "sessions")) ?? [];

        /// <summary>One of a session's permission requests, as its working server last sent them.</summary>
        internal object? permissionRequest(string machine, object? sessionID, object? id)
        {
            if (!defined(id))
            {
                return undefined;
            }
            foreach (var r in array(get(session(machine, sessionID), "permissionRequests")) ?? [])
            {
                if (jsEq(get(r, "id"), id))
                {
                    return r;
                }
            }
            return undefined;
        }

        /// <summary>The audit log's words for a command.</summary>
        internal string summaryOf(string machine, Dictionary<string, object?> cmd)
        {
            object? v(string k) => get(cmd, k);
            string s(string k) => strOr(v(k));
            static string join(params string[] parts) => string.Join(" ", parts.Where(p => p != ""));
            string tagged(string k, string format) => str(v(k)) is { Length: > 0 } x ? string.Format(format, x) : "";
            static string pick(object? x, string k) => get(x, k) is var y && truthy(y) ? jsString(y) : "";
            if (isAccountCommand(s("type")))
            {
                return accountSummary(machine, cmd);
            }
            if (isAutomationCommand(s("type")))
            {
                return automationSummary(machine, cmd);
            }
            switch (s("type"))
            {
                case "file.write":
                {
                    int kb = (Encoding.UTF8.GetByteCount(s("content")) + 1023) / 1024;
                    string created = truthy(v("create")) ? " [new]" : "";
                    return $"{jsSlice(s("path"), 300)}{created} [{kb}KB]";
                }
                case "session.input":
                {
                    var parts = new List<string>
                    {
                        jsSlice(s("text"), 300), tagged("model", "[model: {0}]"), tagged("effort", "[effort: {0}]"),
                        tagged("agentModel", "[model: {0}]"), tagged("agentEffort", "[effort: {0}]"),
                    };
                    foreach (string k in (string[])["ultracode", "fast"])
                    {
                        if (v(k) is var u && defined(u))
                        {
                            parts.Add("[" + k + ": " + (truthy(u) ? "on" : "off") + "]");
                        }
                    }
                    foreach (var f in array(v("files")) ?? [])
                    {
                        string name = jsSlice(strOr(get(f, "name")), 100);
                        int kb = (base64Bytes(strOr(get(f, "data"))) + 1023) / 1024;
                        parts.Add($"[file: {name}, {kb}KB]");
                    }
                    parts.Add(tagged("via", "[via: {0}]"));
                    return join([.. parts]);
                }
                case "session.launch":
                {
                    string trust = truthy(v("trust")) ? "[trust]" : "";
                    string agent = s("agent") is var a && a != "" && a != "claude" ? "[" + a + "]" : "";
                    string model = s("model") != "default" ? tagged("model", "[model: {0}]") : "";
                    return join(s("cwd"), trust, agent, tagged("profile", "[profile: {0}]"), model, tagged("effort", "[effort: {0}]"),
                        sessionAccountSummary(machine, s("agent"), cmd));
                }
                case "folder.create":
                    return posixJoin(s("parent"), s("name"));
                case "repo.clone":
                {
                    string to = truthy(v("name")) ? posixJoin(s("parent"), s("name")) : s("parent");
                    return s("repo") + " → " + to;
                }
                case "repo.register" or "repo.unregister":
                    return jsSlice(s("path"), 300);
                case "session.rename":
                    return jsTrim(s("name"));
                case "session.pin":
                {
                    string pin = isTrue(v("pinned")) ? "[pin]" : "[unpin]";
                    var found = session(machine, v("sessionId"));
                    string name = pick(found, "name");
                    if (name == "")
                    {
                        name = pick(found, "title");
                    }
                    return join(name, pin);
                }
                case "session.fork":
                {
                    string agent = strOr(get(session(machine, v("sessionId")), "agent"));
                    return join(jsTrim(s("name")), sessionAccountSummary(machine, agent, cmd));
                }
                case "session.remove":
                {
                    var found = session(machine, v("sessionId"));
                    string name = "";
                    if (defined(found))
                    {
                        var n = get(found, "name");
                        if (n is null || !defined(n))
                        {
                            n = get(found, "title");
                        }
                        if (defined(n))
                        {
                            name = jsString(n);
                        }
                    }
                    return join(name, tagged("via", "[via: {0}]"));
                }
                case "permission.answer":
                    return answerSummary(cmd, permissionRequest(machine, v("sessionId"), v("permissionId")));
                case "screen.grant" or "screen.revoke":
                {
                    string device = s("device");
                    if (senjus.TryGetValue(device, out var x))
                    {
                        device = x.name;
                    }
                    return join(s("sessionId"), device, s("level"));
                }
                case "session.resume":
                    return join(s("sessionId"), sessionAccountSummary(machine, "", cmd));
                case "session.wake":
                    return s("sessionId");
                case "session.end":
                {
                    var all = sessions(machine);
                    var ids = array(v("sessionIds")) ?? [];
                    var names = new List<string>(ids.Count);
                    foreach (var id in ids)
                    {
                        object? found = undefined;
                        foreach (var x in all)
                        {
                            if (jsEq(get(x, "sessionId"), id))
                            {
                                found = x;
                                break;
                            }
                        }
                        string name = pick(found, "title");
                        if (name == "")
                        {
                            name = pick(found, "name");
                        }
                        if (name == "")
                        {
                            name = jsString(id);
                        }
                        names.Add(name);
                    }
                    return jsSlice(string.Join(", ", names), 300);
                }
                case "session.stopTask":
                {
                    var taskID = v("taskId");
                    if (!defined(taskID))
                    {
                        return "[all]";
                    }
                    foreach (var task in array(get(session(machine, v("sessionId")), "background")) ?? [])
                    {
                        if (jsEq(get(task, "id"), taskID))
                        {
                            string kind = get(task, "kind") is var k && defined(k) ? jsString(k) : "";
                            return $"{jsSlice(strOr(get(task, "title")), 300)} [{kind}]";
                        }
                    }
                    return jsString(taskID);
                }
                case "worktree.remove":
                {
                    string path = s("path");
                    var inside = new List<string>();
                    foreach (var x in sessions(machine))
                    {
                        if (str(get(x, "cwd")) is not { } cwd || cwd != path && !cwd.StartsWith(path + "/", StringComparison.Ordinal))
                        {
                            continue;
                        }
                        string name = pick(x, "name");
                        if (name == "")
                        {
                            name = pick(x, "title");
                        }
                        if (name == "")
                        {
                            name = jsSlice(strOr(get(x, "sessionId")), 8);
                        }
                        inside.Add(name);
                    }
                    string branch = str(v("branch")) is { Length: > 0 } b ? "[branch: " + jsSlice(b, 100) + "]" : "";
                    string force = truthy(v("force")) ? "[force]" : "";
                    string within = inside.Count > 0 ? "[sessions: " + jsSlice(string.Join(", ", inside), 300) + "]" : "";
                    return join(jsSlice(path, 300), branch, force, within, tagged("via", "[via: {0}]"));
                }
                case "session.cancelInput":
                    // What was taken back, as the session listed it waiting.
                    foreach (var x in sessions(machine))
                    {
                        if (!jsEq(get(x, "sessionId"), v("sessionId")))
                        {
                            continue;
                        }
                        foreach (var q in array(get(x, "queuedInputs")) ?? [])
                        {
                            if (jsEq(get(q, "id"), v("inputId")))
                            {
                                return jsSlice(pick(q, "text"), 300);
                            }
                        }
                    }
                    return "";
                case "daemon.update":
                {
                    string from = str(get(machines.GetValueOrDefault(machine), "daemonVersion")) ?? "?";
                    return from + " → " + s("version");
                }
            }
            return "";
        }

        /// <summary>The error to show for a command that asks for more than the working server's gasho-daemon can do, or
        /// "".</summary>
        internal string unsupported(string machine, bool hasMachine, Dictionary<string, object?> cmd)
        {
            bool known = machines.TryGetValue(machine, out var m) && hasMachine;
            object? mf(string k) => known ? get(m, k) : undefined;
            string daemonVersion = strOr(mf("daemonVersion"));
            string t = strOr(cmd.GetValueOrDefault("type"));
            static string old(string what) => "この working server の gasho-daemon は古いため、" + what;
            if (known)
            {
                if (cannotPickAccount(machine, cmd) is { Length: > 0 } pick)
                {
                    return pick;
                }
                if (cannotSetDefault(machine, cmd) is { Length: > 0 } set)
                {
                    return set;
                }
            }
            switch (t)
            {
                case "screen.grant" or "screen.revoke":
                    if (!senjus.ContainsKey(strOr(cmd.GetValueOrDefault("device"))))
                    {
                        return "この Senju は登録されていません。";
                    }
                    if (known && daemons.TryGetValue(machine, out var told) && !told.senjuTold)
                    {
                        return "この working server の gasho-daemon は、Senju の画面の許可を扱えません。Beta 機能「Senju」を On にして、gasho-daemon を更新してください。";
                    }
                    return "";
                case "daemon.update":
                {
                    var update = mf("update");
                    if (truthy(get(update, "canUpdate")))
                    {
                        return "";
                    }
                    return str(get(update, "reason")) ?? updateTooOld;
                }
                case "session.launch":
                {
                    // A gasho-daemon that does not know a profile would start an ordinary session in its place.
                    if (str(cmd.GetValueOrDefault("profile")) is { } profile && known && !stringsOf(mf("profiles")).Contains(profile))
                    {
                        if (profile == "chat")
                        {
                            return old("チャットを起動できません。gasho-daemon を更新してください。");
                        }
                        return old("この設定でセッションを起動できません。gasho-daemon を更新してください。");
                    }
                    // A gasho-daemon that does not know the agent would start Claude Code in its place.
                    string agent = strOr(cmd.GetValueOrDefault("agent"));
                    if (agentNames.GetValueOrDefault(agent) is { Length: > 0 } name && known)
                    {
                        var info = get(mf("agents"), agent);
                        if (!truthy(info))
                        {
                            info = undefined;
                        }
                        if (!truthy(get(info, "canLaunch")))
                        {
                            if (defined(info))
                            {
                                return old(name + " のセッションを起動できません。gasho-daemon を更新してください。");
                            }
                            return "この working server では " + name + " を使えません。" + agentInstallHints.GetValueOrDefault(agent);
                        }
                    }
                    break;
                }
                case "file.write":
                    return !known || versionAtLeast(daemonVersion, filesSince[0], filesSince[1]) ? "" : filesTooOld;
                case "repo.register" or "repo.unregister":
                    return !truthy(mf("connected")) || truthy(mf("repos")) ? "" : old("リポジトリを登録できません。gasho-daemon を更新してください。");
                case "worktree.remove":
                    return !known || truthy(mf("canRemoveWorktree")) ? "" : old("worktree を削除できません。gasho-daemon を更新してください。");
                case "session.end":
                    return !known || truthy(mf("canEnd")) ? "" : old("Gasho の外で開いている会話を終了できません。gasho-daemon を更新してください。");
                case "session.pin":
                    return !known || truthy(mf("canPinSessions")) ? "" : old("タブを固定できません。gasho-daemon を更新してください。");
                case "session.cancelInput":
                    return !known || truthy(mf("canCancelInput")) ? "" : old("送った指示を取り消せません。gasho-daemon を更新してください。");
                case "repo.cloneable":
                    return !known || truthy(mf("canListCloneable")) ? "" : old("GitHub のリポジトリの一覧を出せません。gasho-daemon を更新してください。");
                case "session.skills":
                    return !known || truthy(mf("canListSkills")) ? "" : old("スキルの候補を出せません。gasho-daemon を更新してください。");
                case "account.login.start" or "account.login.code" or "account.login.cancel" or "account.logout" or "account.default.set":
                    if (!known)
                    {
                        return "";
                    }
                    // Antigravity's accounts need a gasho-daemon that handles them: an older one knows only Claude's and
                    // Codex's.
                    if (strOr(cmd.GetValueOrDefault("agent")) == "antigravity" && !truthy(mf("canManageAntigravityAccounts")))
                    {
                        return old(antigravityAccountsTooOld);
                    }
                    return truthy(mf("canManageAccounts")) ? "" : old(accountsTooOld);
                case "account.api.add":
                    return !known || truthy(mf("canAddApiAccount")) ? "" : old(addAPITooOld);
                case "automation.set" or "automation.runs":
                    return !known || truthy(mf("canAutomations")) ? "" : old(automationsTooOld);
                case "automation.create" or "automation.edit" or "automation.remove" or "automation.run" or "automation.chat":
                    return !known || truthy(mf("canReactions")) ? "" : old(reactionsTooOld);
                case "session.history" or "session.resume":
                    return !known || truthy(mf("canResume")) ? "" : old("過去の会話を一覧にも開き直しもできません。gasho-daemon を更新してください。");
                case "permission.answer":
                {
                    object? r = hasMachine ? permissionRequest(machine, get(cmd, "sessionId"), get(cmd, "permissionId")) : undefined;
                    // A question whose hook ran out or never reached gasho-daemon (4rtofl/Gasho.Hub#102): Claude Code asks it
                    // in the terminal now, and no answer from Gasho, not even a deny, would reach it. Any reason, known or
                    // not.
                    if (str(get(r, "unanswerable")) is { Length: > 0 })
                    {
                        return unanswerable;
                    }
                    if (strOr(cmd.GetValueOrDefault("decision")) == "deny")
                    {
                        break;
                    }
                    string tool = strOr(get(r, "toolName"));
                    if (tool == "AskUserQuestion")
                    {
                        if (!truthy(get(r, "questions")))
                        {
                            return old("Gasho からは質問に答えられません。端末か公式アプリで答えてください。");
                        }
                        if (array(get(cmd, "answers")) is not { Count: > 0 })
                        {
                            return "質問には、選んだ答えを添えて答えてください。画面を読み込み直すと、答えを選べます。";
                        }
                    }
                    if (tool == "ExitPlanMode" && !defined(get(r, "plan")))
                    {
                        return old("Gasho からは計画を承認できません。端末か公式アプリで答えてください。");
                    }
                    return "";
                }
                case "session.rename" or "session.fork" or "session.remove":
                    return !known || versionAtLeast(daemonVersion, sessionActionsSince[0], sessionActionsSince[1]) ? ""
                        : old("セッションの名前の変更、フォーク、削除を扱えません。gasho-daemon を更新してください。");
            }
            bool trust = t == "session.launch" && truthy(get(cmd, "trust"));
            if (t == "folder.create" || t == "repo.clone" || trust)
            {
                if (!known || versionAtLeast(daemonVersion, folderActionsSince[0], folderActionsSince[1]))
                {
                    return "";
                }
                if (t == "session.launch")
                {
                    return old("Gasho からフォルダーを信頼できません。gasho-daemon を更新してください。");
                }
                return old("フォルダーの作成と clone を扱えません。gasho-daemon を更新してください。");
            }
            if (t != "session.input")
            {
                return "";
            }
            List<string> have;
            if (array(mf("features")) is { } list)
            {
                have = [];
                foreach (var f in list)
                {
                    if (str(f) is { } s)
                    {
                        have.Add(s);
                    }
                }
            }
            else
            {
                have = legacyFeatures(daemonVersion);
            }
            // A model of the agent's own list (agentModel, agentEffort) needs a gasho-daemon that lists the models of the
            // session's agent, and switches them.
            bool agentCan(string op)
            {
                string agent = strOr(get(session(machine, cmd.GetValueOrDefault("sessionId")), "agent"));
                if (agent == "")
                {
                    agent = "claude";
                }
                var info = get(mf("agents"), agent);
                var ops = array(get(info, "operations")) ?? [];
                return array(get(info, "models")) is not null && ops.Contains(op);
            }
            var files = array(get(cmd, "files")) ?? [];
            var missing = new List<string>();
            foreach (var (asked, can, name) in (ReadOnlySpan<(bool, bool, string)>)
                [
                    (defined(get(cmd, "model")), have.Contains("model"), "モデル"),
                    (defined(get(cmd, "effort")), have.Contains("effort"), "Effort"),
                    (defined(get(cmd, "agentModel")), agentCan("model"), "モデル"),
                    (defined(get(cmd, "agentEffort")), agentCan("effort"), "Effort"),
                    (defined(get(cmd, "ultracode")), have.Contains("ultracode"), "Ultracode"),
                    (defined(get(cmd, "fast")), have.Contains("fast"), "Fast"),
                    (files.Count > 0, have.Contains("files"), "ファイルの添付"),
                ])
            {
                if (asked && !can && !missing.Contains(name))
                {
                    missing.Add(name);
                }
            }
            if (missing.Count == 0)
            {
                return "";
            }
            return old("次のものを扱えません：" + string.Join("、", missing) + "。gasho-daemon を更新してください。");
        }

        void onClientClose(conn c)
        {
            removeClient(c);
            presence.Remove(c);
            watching.Remove(c);
            foreach (var (id, x) in commands.ToArray())
            {
                if (x.client == c)
                {
                    commands.Remove(id);
                }
            }
            foreach (var (id, r) in pending.ToArray())
            {
                if (r.client == c)
                {
                    pending.Remove(id);
                }
            }
            onPluginClientClose(c);
            onTerminalClientClose(c);
        }

        // ---- devices ----

        /// <summary>Closes connections of devices revoked elsewhere (the command line), and takes their machines off the
        /// browsers.</summary>
        void checkRevocations()
        {
            var ids = new List<string>(order.Concat(senjuOrder));
            foreach (var c in clients)
            {
                if (!ids.Contains(c.device))
                {
                    ids.Add(c.device);
                }
            }
            if (store.RevokedSince(ctx, ids) is { Count: > 0 } revoked)
            {
                disconnectRevoked(revoked);
            }
        }

        void disconnectRevoked(List<string> ids)
        {
            foreach (string id in ids)
            {
                senjuRevoked(id);
                if (daemons.Remove(id, out var d))
                {
                    forgetFollowsHub(id);
                    forgetScreenMachine(id);
                    if (daemonConns.Contains(d))
                    {
                        close(d, CloseInvalidCredentials, "registration revoked");
                    }
                    onTerminalDaemonRevoked(id);
                }
                foreach (var c in clients.ToArray())
                {
                    if (c.device != id)
                    {
                        continue;
                    }
                    removeClient(c);
                    close(c, CloseUnauthorized, "registration revoked");
                    presence.Remove(c);
                    watching.Remove(c);
                    onPluginClientClose(c);
                    onTerminalClientClose(c);
                }
                memory.Remove(id);
                forgetUsage(id);
                tellTokenDays.Remove(id);
                if (removeMachine(id))
                {
                    const string gone = "working server の登録が外されました。";
                    failMachine(id, gone);
                    failMedia(id, gone);
                    broadcast(obj(("type", "machine.removed"), ("id", id)));
                    onPluginDaemonClose(id);
                }
            }
        }

        // ---- helpers ----

        /// <summary>Names a worktree of a machine, or takes its name away, for every browser.</summary>
        internal Dictionary<string, object?> nameWorktree(string machine, object? dir, object? name)
        {
            if (folderError(dir) is { Length: > 0 } wrong)
            {
                return failed(wrong);
            }
            var (given, bad) = worktreeNameOf(name);
            if (bad != "")
            {
                return failed(bad);
            }
            store.SetWorktreeName(ctx, machine, strOr(dir), given);
            var names = store.WorktreeNames(ctx, machine);
            if (machines.TryGetValue(machine, out var m))
            {
                if (names is null)
                {
                    m.Remove("worktreeNames");
                }
                else
                {
                    m["worktreeNames"] = names;
                }
            }
            broadcastMachine(machine);
            return succeeded();
        }

        /// <summary>Tells every browser that a working server's memory is no longer known, if it was.</summary>
        internal void forgetMemory(string id)
        {
            if (memory.Remove(id))
            {
                broadcast(obj(("type", "machine.memory"), ("machine", id)));
            }
        }

        internal void failRequest(pendingRequest r, string e)
        {
            Dictionary<string, object?> msg;
            if (r.kind == requestKind.graph)
            {
                msg = obj(("type", "git.graph"), ("machine", r.machine), ("sessionId", r.sessionID), ("repo", r.repo), ("error", e));
            }
            else if ((r.kind == requestKind.dir || r.kind == requestKind.file) && defined(r.path))
            {
                string kind = r.kind == requestKind.file ? "file" : "dir";
                msg = obj(("type", kind), ("machine", r.machine), ("sessionId", r.sessionID), ("path", r.path), ("error", e));
            }
            else
            {
                msg = obj(("type", "transcript.page"), ("machine", r.machine), ("sessionId", r.sessionID),
                    ("entries", new List<object?>()), ("start", 0), ("total", 0), ("error", e));
            }
            send(r.client, msg);
        }

        internal void failPending(Func<pendingRequest, bool> match, string e)
        {
            // In the order they were made, as the TypeScript gasho-hub's Map keeps them.
            var ids = pending.Where(x => match(x.Value)).OrderBy(x => x.Value.seq).Select(x => x.Key).ToList();
            foreach (string id in ids)
            {
                pending.Remove(id, out var r);
                failRequest(r!, e);
            }
        }

        internal void failCommands(Func<pendingCommand, bool> match, string e)
        {
            var ids = commands.Where(x => match(x.Value)).OrderBy(x => x.Value.seq).Select(x => x.Key).ToList();
            foreach (string id in ids)
            {
                commands.Remove(id, out var c);
                send(c!.client, new Dictionary<string, object?>
                {
                    ["type"] = "command.result",
                    ["requestId"] = c.clientRequestID,
                    ["machine"] = c.machine,
                    ["result"] = failed(e),
                });
            }
        }

        /// <summary>A gasho-daemon's connection closed, or its device revoked: the requests and commands waiting for its
        /// answer are answered with why.</summary>
        void failMachine(string id, string why)
        {
            failPending(r => jsEq(r.machine, id), why);
            failCommands(c => jsEq(c.machine, id), why);
        }

        // ---- the steps the features fill in ----

        /// <summary>The snapshot: the hooks of tools kept in memory, among the events by their time (withToolHooks,
        /// Daemon.cs).</summary>
        partial void withToolHooks(ref List<object?> events);

        /// <summary>The snapshot: the plugins (pluginInfos, plugins.go, 4rtofl/Gasho.Hub#215). Left out until written.
        /// </summary>
        partial void pluginInfos(ref object? plugins);

        /// <summary>The snapshot: the events the plugins keep (pluginEvents, plugins.go, 4rtofl/Gasho.Hub#215). Left out
        /// until written.</summary>
        partial void pluginEventsOf(ref object? events);

        /// <summary>The snapshot: the usage of each working server's default account (defaultUsage, usage.go,
        /// 4rtofl/Gasho.Hub#214). {} until written.</summary>
        partial void defaultUsage(ref object? usage);

        /// <summary>The snapshot: what the page is told of the Beta features (betaInfo, beta.go, 4rtofl/Gasho.Hub#215).
        /// Left out until written.</summary>
        partial void betaInfo(conn c, ref object? beta);

        /// <summary>serverInfo: the headings (headings.List, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoHeadings(Dictionary<string, object?> info);

        /// <summary>serverInfo: the sidebar's items, when changed (sidebaritems.Get, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoSidebarItems(Dictionary<string, object?> info);

        /// <summary>serverInfo: the release channel (storedChannel, channel.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoChannel(Dictionary<string, object?> info);

        /// <summary>features: what a page says of itself for the Beta features (betaSaid, beta.go, 4rtofl/Gasho.Hub#215).
        /// </summary>
        partial void betaSaid(conn c, Dictionary<string, object?> msg);

        /// <summary>A message from a browser: a person did something on a screen (noteInput, staging.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void noteInput(string t);

        /// <summary>A browser's connection closed, or its device revoked (onPluginClientClose, plugins.go,
        /// 4rtofl/Gasho.Hub#215).</summary>
        partial void onPluginClientClose(conn c);

        /// <summary>A browser's connection closed, or its device revoked: its terminals closed (onTerminalClientClose,
        /// terminal.go, 4rtofl/Gasho.Hub#214).</summary>
        partial void onTerminalClientClose(conn c);

        /// <summary>A working server's device revoked: the usage read of it forgotten (forgetUsage, usage.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void forgetUsage(string id);
    }

    /// <summary>path.posix.join(a, b) of Node.js.</summary>
    internal static string posixJoin(string a, string b)
    {
        string joined = b;
        if (a == "")
        {
        }
        else if (b == "")
        {
            joined = a;
        }
        else
        {
            joined = a + "/" + b;
        }
        bool absolute = joined.StartsWith('/');
        var parts = new List<string>();
        foreach (string p in joined.Split('/'))
        {
            switch (p)
            {
                case "" or ".":
                    break;
                case "..":
                    if (parts.Count > 0 && parts[^1] != "..")
                    {
                        parts.RemoveAt(parts.Count - 1);
                    }
                    else if (!absolute)
                    {
                        parts.Add("..");
                    }
                    break;
                default:
                    parts.Add(p);
                    break;
            }
        }
        string body = string.Join("/", parts);
        string trailing = joined.EndsWith('/') && body != "" ? "/" : "";
        if (absolute)
        {
            return "/" + body + trailing;
        }
        if (body == "")
        {
            return ".";
        }
        return body + trailing;
    }
}
