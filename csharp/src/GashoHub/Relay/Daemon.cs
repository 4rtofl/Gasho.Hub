// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for gasho-daemons (/ws/daemon), as go/internal/relay/daemon.go: a message from one (looked up in
// the registration table, Table.cs, once it said hello), its hello and the welcome, and its connection closed.
//
// The skeleton is 4rtofl/Gasho.Hub#221's, the types of message daemon.go takes 4rtofl/Gasho.Hub#208's (sessions is in
// Sessions.cs). The other features register their own (usage, automations, media, plugin.*, terminal.*) and fill in the
// partial methods.

namespace Gasho.Hub.Relay;

using Gasho.Hub.HubLog;
using Gasho.Hub.Json;
using Gasho.Hub.Store;

public static partial class relay
{
    public sealed partial class Hub
    {
        void onDaemonMessage(conn c, Dictionary<string, object?> msg, Dictionary<string, json.RawMessage>? raw)
        {
            if (!daemonConns.Contains(c))
            {
                return;
            }
            string t = strOr(msg.GetValueOrDefault("type"));
            if (t == "hello")
            {
                hello(c, msg);
                return;
            }
            string id = c.machine;
            if (id == "")
            {
                close(c, CloseInvalidCredentials, "hello first");
                return;
            }
            if (!machines.TryGetValue(id, out var m))
            {
                return;
            }
            m["lastSeen"] = now();
            if (daemonTable is not null && daemonTable.TryGetValue(t, out var f))
            {
                f(this, new DaemonMessage(c, t, id, m, msg, raw));
            }
        }

        // ---- the types of message daemon.go takes ----

        internal static readonly bool daemonTaken =
            Daemon(static (h, d) => h.onMemory(d), "memory") &&
            Daemon(static (h, d) => h.onTokenDays(d), "token.days") &&
            Daemon(static (h, d) => h.onTranscriptAppend(d), "transcript.append") &&
            Daemon(static (h, d) => h.onTranscriptTurn(d), "transcript.turn") &&
            Daemon(static (h, d) => h.onCapabilities(d), "capabilities") &&
            Daemon(static (h, d) => h.onRepos(d), "repos") &&
            Daemon(static (h, d) => h.onCommandResult(d), "command.result") &&
            Daemon(static (h, d) => h.transcriptPage(d.Machine, d.Raw), "transcript.page") &&
            Daemon(static (h, d) => h.onGitGraph(d), "git.graph") &&
            Daemon(static (h, d) => h.onDirOrFile(d), "dir", "file") &&
            Daemon(static (h, d) => h.onWorktreeName(d), "worktree.name") &&
            Daemon(static (h, d) => h.onHook(d.Machine, d.Msg), "hook");

        /// <summary>Whether a working server asked for its token days (token.days); a browser is told reported when one
        /// did, or days are kept.</summary>
        internal readonly HashSet<string> tellTokenDays = new(StringComparer.Ordinal);

        void onMemory(DaemonMessage d)
        {
            if (get(d.Msg, "memory") is var memory && isMemory(memory))
            {
                this.memory[d.Machine] = memory;
                broadcast(new Dictionary<string, object?> { ["type"] = "machine.memory", ["machine"] = d.Machine, ["memory"] = memory });
            }
            else
            {
                forgetMemory(d.Machine);
            }
        }

        void onTokenDays(DaemonMessage d)
        {
            var days = tokenDaysOf(get(d.Msg, "days"));
            tellTokenDays.Add(d.Machine);
            var keptDays = new List<store.TokenDay>(days.Count);
            var told = new List<object?>(days.Count);
            foreach (var day in days)
            {
                keptDays.Add(new store.TokenDay(day.Day, day.Tokens));
                told.Add(new List<object?> { day.Day, day.Tokens });
            }
            // Without days, it only forgets old ones, which changes nothing most of the time (as MarkRead): only a failure
            // tells how writes go. With days, it writes them, and its working ends the failures of token_days.
            Exception? err = null;
            try
            {
                store.SaveTokenDays(ctx, d.Machine, keptDays, now());
            }
            catch (Exception e)
            {
                err = e;
            }
            if (err is not null || keptDays.Count > 0)
            {
                keptWrite("token_days", err);
            }
            broadcast(new Dictionary<string, object?> { ["type"] = "token.days.update", ["machine"] = d.Machine, ["days"] = told });
        }

        void onTranscriptAppend(DaemonMessage d)
        {
            var (entries, leftOut) = transcriptEntriesOf(get(d.Msg, "entries"));
            logLeftOutEntries(d.Machine, get(d.Msg, "sessionId"), leftOut);
            if (leftOut > 0)
            {
                d.Msg["entries"] = entries;
            }
            transcriptAppend(d.Machine, d.Msg);
        }

        void onTranscriptTurn(DaemonMessage d)
        {
            if (isObject(get(d.Msg, "turn")))
            {
                transcriptTurn(d.Machine, d.Msg);
            }
        }

        void onCapabilities(DaemonMessage d)
        {
            capabilities(d.M, d.Msg);
            broadcastMachine(d.Machine);
            daemonBetaSaid(d.Conn, d.Msg);
            betaChanged();
        }

        void onRepos(DaemonMessage d)
        {
            d.M["repos"] = array(get(d.Msg, "repos")) ?? [];
            broadcastMachine(d.Machine);
        }

        void onCommandResult(DaemonMessage d)
        {
            if (str(get(d.Msg, "requestId")) is not { } rid || !commands.Remove(rid, out var cmd))
            {
                return;
            }
            var result = get(d.Msg, "result");
            if (isAccountCommand(cmd.kind))
            {
                result = accountResultOf(result, cmd.secret);
            }
            send(cmd.client, obj(("type", "command.result"), ("requestId", cmd.clientRequestID), ("machine", d.Machine), ("result", result)));
        }

        void onGitGraph(DaemonMessage d)
        {
            string rid = strOr(get(d.Msg, "requestId"));
            if (!pending.TryGetValue(rid, out var req) || req.kind != requestKind.graph)
            {
                return;
            }
            pending.Remove(rid);
            send(req.client, obj(("type", "git.graph"), ("machine", d.Machine), ("sessionId", get(d.Msg, "sessionId")), ("repo", req.repo),
                ("graph", get(d.Msg, "graph")), ("error", get(d.Msg, "error"))));
        }

        void onDirOrFile(DaemonMessage d)
        {
            string rid = strOr(get(d.Msg, "requestId"));
            var want = d.Type == "file" ? requestKind.file : requestKind.dir;
            if (!pending.TryGetValue(rid, out var req) || !defined(req.path) || req.kind != want)
            {
                return;
            }
            pending.Remove(rid);
            send(req.client, obj(("type", d.Type), ("machine", d.Machine), ("sessionId", req.sessionID), ("path", req.path), (d.Type, get(d.Msg, d.Type)),
                ("error", get(d.Msg, "error"))));
        }

        void onWorktreeName(DaemonMessage d)
        {
            if (str(get(d.Msg, "requestId")) is not { } rid || jsLen(rid) > 100)
            {
                return;
            }
            var result = nameWorktree(d.Machine, get(d.Msg, "path"), get(d.Msg, "name"));
            send(d.Conn, new Dictionary<string, object?> { ["type"] = "worktree.name.result", ["requestId"] = rid, ["result"] = result });
        }

        /// <summary>Keeps what a working server's gasho-daemon says it can do.</summary>
        internal void capabilities(Dictionary<string, object?> m, Dictionary<string, object?> msg)
        {
            followsHubSaid(m, msg);
            set(m, "canLaunch", get(msg, "canLaunch"));
            set(m, "folders", get(msg, "folders"));
            set(m, "folderRepos", array(get(msg, "folderRepos")) is not null ? get(msg, "folderRepos") : undefined);
            object? models = undefined;
            if (array(get(msg, "models")) is { } list)
            {
                var keptModels = new List<object?>();
                foreach (var o in list)
                {
                    if (isModel(get(o, "id")) && str(get(o, "name")) is { } name && jsLen(name) >= 1 && jsLen(name) <= 60)
                    {
                        keptModels.Add(new Dictionary<string, object?> { ["id"] = get(o, "id"), ["name"] = name });
                    }
                }
                models = keptModels;
            }
            set(m, "models", models);
            set(m, "claudeSubscriptionType", str(get(msg, "claudeSubscriptionType")) is { } sub && isSubscriptionType(sub) ? sub : undefined);
            set(m, "modelsAt", finite(get(msg, "modelsAt")) is not null ? get(msg, "modelsAt") : undefined);
            set(m, "features", featuresOf(get(msg, "features")));
            foreach (string key in (string[])["canResume", "canEnd", "canRemoveWorktree", "canListSkills", "canReadUsage", "canTerminal", "canManageAccounts", "canCancelInput", "canAutomations", "canListCloneable", "canPickAccount", "canPickCodexAccount", "canReadAccountUsage", "canManageAntigravityAccounts", "canPickAntigravityAccount", "canAddApiAccount"])
            {
                set(m, key, isTrue(get(msg, key)) ? true : undefined);
            }
            set(m, "agents", agentsOf(get(msg, "agents")));
            set(m, "accounts", machineAccountsOf(get(msg, "accounts")));
            set(m, "profiles", profilesOf(get(msg, "profiles")));
            set(m, "update", updateInfoFor(strOr(m.GetValueOrDefault("daemonVersion")), get(msg, "update")));
        }

        /// <summary>Relays a page of a transcript to the browser that asked for it, its entries as they came (those left
        /// out aside).</summary>
        internal void transcriptPage(string id, Dictionary<string, json.RawMessage>? raw)
        {
            if (raw is null || !raw.TryGetValue("requestId", out var r) || decode(r.Bytes) is not string rid)
            {
                return;
            }
            if (!pending.TryGetValue(rid, out var req) || req.kind != requestKind.transcript)
            {
                return;
            }
            pending.Remove(rid);
            var pairs = new List<(string Key, object? Value)>(raw.Count + 2) { ("type", "transcript.page") };
            // The page's own machine, if it says one, stands (as {type, machine, ...rest} in the TypeScript gasho-hub).
            if (!raw.ContainsKey("machine"))
            {
                pairs.Add(("machine", id));
            }
            var keys = raw.Keys.Where(k => k != "type" && k != "requestId").Order(utf8.Order);
            foreach (string k in keys)
            {
                var v = raw[k];
                if (k == "entries")
                {
                    (v, int leftOut) = keptEntries(v);
                    logLeftOutEntries(id, req.sessionID, leftOut);
                }
                pairs.Add((k, v));
            }
            sendBytes(req.client, @object([.. pairs]));
        }

        void logLeftOutEntries(string id, object? sessionID, int leftOut)
        {
            if (leftOut > 0)
            {
                hublog.Log($"{strOr(get(machines.GetValueOrDefault(id), "name"))}: left out {leftOut} entr(ies) of session {jsString(sessionID)} without the fields an entry must have");
            }
        }

        void onHook(string id, Dictionary<string, object?> msg)
        {
            var ev = get(msg, "event");
            if (!isHookEvent(ev))
            {
                return;
            }
            var @event = boundedHook((Dictionary<string, object?>)ev!);
            @event["machine"] = id;
            if (@event.GetValueOrDefault("event") is string e && toolHookEvents.Contains(e))
            {
                keepToolHook(@event);
            }
            else
            {
                kept("events", () => store.AddEvent(ctx, @event));
            }
            broadcast(new Dictionary<string, object?> { ["type"] = "event", ["event"] = @event });
            string sessionID = strOr(@event.GetValueOrDefault("sessionId"));
            object? session = undefined;
            foreach (var s in array(get(machines.GetValueOrDefault(id), "sessions")) ?? [])
            {
                if (str(get(s, "sessionId")) is { } sid && sid == sessionID)
                {
                    session = s;
                    break;
                }
            }
            // Gasho shows only the sessions it started; one known to be started elsewhere gets no notification.
            if (defined(session) && !truthy(get(session, "managed")))
            {
                return;
            }
            var made = notificationFor(id, @event, session, newID());
            bool lastUnread = false;
            if (gate.lastOf(id, sessionID) is { Length: > 0 } last)
            {
                lastUnread = store.NotificationUnread(ctx, last);
            }
            if (!gate.pass(id, @event, made, _ => lastUnread) || made is null)
            {
                return;
            }
            kept("notifications", () => store.AddNotification(ctx, made));
            broadcast(new Dictionary<string, object?> { ["type"] = "notification", ["notification"] = made });
            if (src.Notify is not { } notify)
            {
                return;
            }
            // The badge counts this session too when the notification is what makes it wait.
            int badge = waitingCount();
            if (made.GetValueOrDefault("kind") is "permission" && strOr(get(session, "status")) != "waiting")
            {
                badge++;
            }
            string label = sessionLabel(session, sessionID);
            var onScreen = new List<string>();
            foreach (var c in clients)
            {
                if (this.onScreen(c.device))
                {
                    onScreen.Add(c.device);
                }
            }
            _ = Task.Run(() => notify(made, label, badge, onScreen));
        }

        internal readonly notificationGate gate = new();

        /// <summary>The latest hooks of tools, in the order they came: kept here, not in hub.db.</summary>
        internal readonly List<object?> toolHooks = [];

        /// <summary>Keeps a hook of a tool among the latest recentEvents.</summary>
        void keepToolHook(Dictionary<string, object?> @event)
        {
            toolHooks.Add(@event);
            if (toolHooks.Count > recentEvents)
            {
                toolHooks.RemoveRange(0, toolHooks.Count - recentEvents);
            }
        }

        // The latest recentEvents of the events of hub.db (oldest first) and the hooks of tools kept, by their time; of
        // one time, those of hub.db first.
        partial void withToolHooks(ref List<object?> events)
        {
            var all = new List<object?>(events.Count + toolHooks.Count);
            all.AddRange(events);
            all.AddRange(toolHooks);
            // OrderBy is stable, as slices.SortStableFunc.
            var sorted = all.OrderBy(e => finite(get(e, "at")) ?? 0).ToList();
            events = sorted.GetRange(Math.Max(0, sorted.Count - recentEvents), Math.Min(sorted.Count, recentEvents));
        }

        void hello(conn c, Dictionary<string, object?> msg)
        {
            store.Device? device = null;
            if (msg.GetValueOrDefault("machineId") is string id && msg.GetValueOrDefault("token") is string token)
            {
                device = store.VerifyDevice(ctx, id, token, store.Machine);
            }
            if (device is not { } d)
            {
                close(c, CloseInvalidCredentials, "invalid credentials");
                return;
            }
            if (daemons.TryGetValue(d.ID, out var previous) && previous != c && daemonConns.Contains(previous))
            {
                close(previous, CloseReplaced, "replaced by a new connection");
            }
            c.machine = d.ID;
            daemons[d.ID] = c;
            // Said again by its capabilities.
            forgetFollowsHub(d.ID);
            if (!machines.TryGetValue(d.ID, out var m))
            {
                m = obj(("id", d.ID), ("name", d.Name), ("connected", false), ("lastSeen", now()), ("sessions", new List<object?>()), ("sessionsSeq", 0L));
                machines[d.ID] = m;
                order.Add(d.ID);
            }
            m["name"] = d.Name;
            m["connected"] = true;
            m["lastSeen"] = now();
            set(m, "daemonVersion", stringOrUndefined(msg.GetValueOrDefault("daemonVersion")));
            // Said again by its capabilities and plugin.status; an update that ended with the restart is over.
            m.Remove("update");
            m.Remove("pluginApi");
            kept("machines", () => store.SaveMachine(ctx, m));
            kept("devices", () => store.TouchDevice(ctx, d.ID, now()));
            send(c, obj(("type", "welcome")));
            // Always, so that gasho-daemon need not take a channel for granted (one that does not know it passes it by).
            helloChannel(c);
            // Nothing to tell when neither is set: gasho-daemon starts each connection without them.
            helloLaunchDefaults(c);
            helloAgentDefaults(c);
            broadcastMachine(d.ID);
            // What the connection it replaces told: this gasho-daemon may be one that does not tell it.
            forgetMemory(d.ID);
            // Its version may have changed; what it knows, it says again in its capabilities.
            betaChanged();
            onPluginDaemonReady(c);
        }

        void onDaemonClose(conn c)
        {
            if (!daemonConns.Remove(c))
            {
                return;
            }
            string id = c.machine;
            if (id == "" || !daemons.TryGetValue(id, out var d) || d != c)
            {
                return;
            }
            daemons.Remove(id);
            forgetFollowsHub(id);
            if (machines.TryGetValue(id, out var m))
            {
                m["connected"] = false;
                m["lastSeen"] = now();
                // Not kept in the database: kept while offline, it would be shown or not as the Gasho server restarted
                // since.
                m.Remove("pluginApi");
                kept("machines", () => store.SaveMachine(ctx, m));
                broadcastMachine(id);
            }
            forgetMemory(id);
            // A read under way will not be answered; what was read stays, shown as of its time.
            usageDaemonClosed(id);
            const string gone = "working server との接続が切れました。";
            failMachine(id, gone);
            failMedia(id, gone);
            onTerminalDaemonClose(id, gone);
            betaChanged();
            onPluginDaemonClose(id);
        }

        // ---- the steps the features fill in ----

        /// <summary>hello, a device revoked, a connection closed: what the gasho-daemon said of canFollowHub is forgotten
        /// (followsHub, follow.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void forgetFollowsHub(string id);

        /// <summary>hello: the release channel told (releaseChannelMessage, channel.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void helloChannel(conn c);

        /// <summary>hello: the default effort and model told; nothing to tell when neither is set.</summary>
        void helloLaunchDefaults(conn c)
        {
            string effort = defaultEffort(), model = defaultModel();
            if (effort != "" || model != "")
            {
                send(c, launchDefaults(effort, model));
            }
        }

        /// <summary>hello: the defaults of the agents that list their models told, when there are some.</summary>
        void helloAgentDefaults(conn c)
        {
            var defaults = agentDefaults();
            if (defaults.Count > 0)
            {
                send(c, new Dictionary<string, object?> { ["type"] = "agent.defaults", ["defaults"] = defaults });
            }
        }

        /// <summary>capabilities: what a gasho-daemon says it knows of the Beta features (daemonBetaSaid, beta.go,
        /// 4rtofl/Gasho.Hub#215).</summary>
        partial void daemonBetaSaid(conn c, Dictionary<string, object?> msg);

        /// <summary>hello, capabilities, a connection closed: what each part is told of the Beta features, sent again
        /// where it changed (betaChanged, beta.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void betaChanged();

        /// <summary>capabilities: what a gasho-daemon says it knows of the Beta features (daemonBetaSaid, beta.go,
        /// 4rtofl/Gasho.Hub#215).</summary>
        partial void daemonBetaSaid(conn c, Dictionary<string, object?> msg);

        /// <summary>hello: the plugins told to the gasho-daemon (onPluginDaemonReady, plugins.go, 4rtofl/Gasho.Hub#215).
        /// </summary>
        partial void onPluginDaemonReady(conn c);

        /// <summary>A gasho-daemon's connection closed: a read of usage under way will not be answered (usage.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void usageDaemonClosed(string id);


        /// <summary>A gasho-daemon's connection closed, or its device revoked: the reads of /media/ waiting for it fail
        /// with why (failMedia, media.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void failMedia(string id, string why);

        /// <summary>A gasho-daemon's connection closed: its terminals end with why (onTerminalDaemonClose, terminal.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void onTerminalDaemonClose(string id, string why);

        /// <summary>A gasho-daemon's device revoked: its terminals end with terminal.go's terminalRevoked
        /// (4rtofl/Gasho.Hub#214).</summary>
        partial void onTerminalDaemonRevoked(string id);

        /// <summary>A gasho-daemon's connection closed, or its device revoked: its plugins' state told (onPluginDaemonClose,
        /// plugins.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void onPluginDaemonClose(string id);
    }

    /// <summary>The hooks of tools. They are most of the hooks there are, and of use only while recent (what a session is
    /// working on, the plugins' useSessionActivity), so they are kept in memory rather than in hub.db, and are gone once
    /// gasho-hub restarts (4rtofl/Gasho.Epic#44).</summary>
    internal static readonly string[] toolHookEvents = ["PreToolUse", "PostToolUse", "PostToolUseFailure"];

    /// <summary>A page's entries without those transcriptEntriesOf leaves out, each as it came, and how many it left out.
    /// What is not a list is kept as it is. A page (up to 16 MB) is decoded once; it is split into the bytes of each entry
    /// only when one is left out.</summary>
    internal static (json.RawMessage Entries, int LeftOut) keptEntries(json.RawMessage raw)
    {
        if (!json.TryUnmarshal(raw.Bytes, out var v) || v is not List<object?> entries)
        {
            return (raw, 0);
        }
        if (entries.All(isTranscriptEntry) || json.Elements(raw.Bytes) is not { } list)
        {
            return (raw, 0);
        }
        var kept = new MemoryStream();
        kept.WriteByte((byte)'[');
        int n = 0;
        for (int i = 0; i < list.Count; i++)
        {
            if (isTranscriptEntry(entries[i]))
            {
                if (n++ > 0)
                {
                    kept.WriteByte((byte)',');
                }
                kept.Write(list[i].Bytes);
            }
        }
        kept.WriteByte((byte)']');
        return (new json.RawMessage(kept.ToArray()), list.Count - n);
    }

    internal static object? stringOrUndefined(object? v) => v is string s ? s : undefined;

    /// <summary>^[a-z][a-z0-9_-]{0,31}$.</summary>
    internal static bool isSubscriptionType(string s)
    {
        if (s.Length < 1 || s.Length > 32 || s[0] < 'a' || s[0] > 'z')
        {
            return false;
        }
        for (int i = 1; i < s.Length; i++)
        {
            char c = s[i];
            if (!(c is >= 'a' and <= 'z' || c is >= '0' and <= '9' || c == '_' || c == '-'))
            {
                return false;
            }
        }
        return true;
    }
}
