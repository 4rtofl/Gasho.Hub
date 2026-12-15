// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for browsers (/ws/client), as go/internal/relay/client.go: what a browser is given as it connects
// (the snapshot), a message from one (looked up in the registration table, Table.cs), its connection closed, and the
// devices revoked.
//
// The skeleton is 4rtofl/Gasho.Hub#221's; the types of message and what the partial methods do are the features'
// (4rtofl/Gasho.Hub#208 for the rest of client.go: the commands, transcript.get, the defaults, presence...).

namespace Gasho.Hub.Relay;

using Gasho.Hub.Store;

public static partial class relay
{
    internal const string noAnswer = "working server から応答がありません。";

    internal static Dictionary<string, object?> failed(string e) => new() { ["ok"] = false, ["error"] = e };

    internal static Dictionary<string, object?> succeeded() => new() { ["ok"] = true };

    /// <summary>How long a command waits for its working server's result.</summary>
    internal static TimeSpan commandTimeout(string t) => t switch
    {
        "session.launch" or "session.resume" => launchTimeout,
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

    public sealed partial class Hub
    {
        internal static readonly bool pingTaken = Client(static (h, m) => h.send(m.Conn, obj(("type", "pong"))), "ping");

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
                ("beta", beta)));
            clients.Add(c);
        }

        /// <summary>The Gasho server itself for a browser (snapshot.server): what Sources.Server gives, with what the
        /// relay keeps of it.</summary>
        internal Dictionary<string, object?> serverInfo()
        {
            var info = serverSource();
            serverInfoClient(info);
            serverInfoHeadings(info);
            serverInfoSidebarItems(info);
            serverInfoChannel(info);
            serverInfoWrites(info);
            return info;
        }

        void onClientMessage(conn c, Dictionary<string, object?> msg)
        {
            if (!isClient(c))
            {
                return;
            }
            heardFrom(c);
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

        void onClientClose(conn c)
        {
            removeClient(c);
            clientClosed(c);
            onPluginClientClose(c);
            onTerminalClientClose(c);
        }

        // ---- devices ----

        /// <summary>Closes connections of devices revoked elsewhere (the command line), and takes their machines off the
        /// browsers.</summary>
        void checkRevocations()
        {
            var ids = new List<string>(order);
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
                if (daemons.Remove(id, out var d))
                {
                    forgetFollowsHub(id);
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
                    clientRevoked(c);
                    onPluginClientClose(c);
                    onTerminalClientClose(c);
                }
                memory.Remove(id);
                forgetUsage(id);
                machineRevoked(id);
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

        internal void serverResult(conn c, object? requestID, object? result) =>
            send(c, new Dictionary<string, object?> { ["type"] = "server.result", ["requestId"] = requestID, ["result"] = result });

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

        // ---- the steps the features fill in ----

        /// <summary>The snapshot: the hooks of tools kept in memory, among the events by their time (withToolHooks,
        /// daemon.go, 4rtofl/Gasho.Hub#208).</summary>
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

        /// <summary>serverInfo: the defaults (defaultAgent, defaultEffort, defaultModel, homeNotificationKinds,
        /// agentDefaults: client.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void serverInfoClient(Dictionary<string, object?> info);

        /// <summary>serverInfo: the headings (headings.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoHeadings(Dictionary<string, object?> info);

        /// <summary>serverInfo: the sidebar's items, when changed (sidebaritems.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoSidebarItems(Dictionary<string, object?> info);

        /// <summary>serverInfo: the release channel (channel.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void serverInfoChannel(Dictionary<string, object?> info);

        /// <summary>features: what a page says of itself for the Beta features (betaSaid, beta.go, 4rtofl/Gasho.Hub#215).
        /// </summary>
        partial void betaSaid(conn c, Dictionary<string, object?> msg);

        /// <summary>serverInfo: the writes to hub.db that fail (dbWriteFailed, writes.go, 4rtofl/Gasho.Hub#208).
        /// </summary>
        partial void serverInfoWrites(Dictionary<string, object?> info);

        /// <summary>A message from a browser: when its page was last heard from (presence, client.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void heardFrom(conn c);

        /// <summary>A message from a browser: a person did something on a screen (noteInput, staging.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void noteInput(string t);

        /// <summary>A message from a browser that no feature registered: a command relayed to a working server, when it
        /// is one (commandTypes, relayCommand: Go's default case, client.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void clientCommand(ClientMessage m);

        /// <summary>A browser's connection closed: its presence, what it watches, its commands and requests forgotten
        /// (client.go, watch.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void clientClosed(conn c);

        /// <summary>A browser's device revoked: its presence and what it watches forgotten (client.go, watch.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void clientRevoked(conn c);

        /// <summary>A browser's connection closed, or its device revoked (onPluginClientClose, plugins.go,
        /// 4rtofl/Gasho.Hub#215).</summary>
        partial void onPluginClientClose(conn c);

        /// <summary>A browser's connection closed, or its device revoked: its terminals closed (onTerminalClientClose,
        /// terminal.go, 4rtofl/Gasho.Hub#214).</summary>
        partial void onTerminalClientClose(conn c);

        /// <summary>A working server's device revoked: the usage read of it forgotten (forgetUsage, usage.go,
        /// 4rtofl/Gasho.Hub#214).</summary>
        partial void forgetUsage(string id);

        /// <summary>A working server's device revoked: what else is kept of it forgotten (tellTokenDays, daemon.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void machineRevoked(string id);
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
