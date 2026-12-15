// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay does for gasho-daemons (/ws/daemon), as go/internal/relay/daemon.go: a message from one (looked up in
// the registration table, Table.cs, once it said hello), its hello and the welcome, and its connection closed.
//
// The skeleton is 4rtofl/Gasho.Hub#221's; the types of message and what the partial methods do are the features'
// (4rtofl/Gasho.Hub#208 for the rest of daemon.go: sessions, memory, token.days, transcripts, command.result, hook...).

namespace Gasho.Hub.Relay;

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

        /// <summary>Tells every browser that a working server's memory is no longer known, if it was.</summary>
        internal void forgetMemory(string id)
        {
            if (memory.Remove(id))
            {
                broadcast(obj(("type", "machine.memory"), ("machine", id)));
            }
        }

        // ---- the steps the features fill in ----

        /// <summary>hello, a device revoked, a connection closed: what the gasho-daemon said of canFollowHub is forgotten
        /// (followsHub, follow.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void forgetFollowsHub(string id);

        /// <summary>hello: the release channel told (releaseChannelMessage, channel.go, 4rtofl/Gasho.Hub#215).</summary>
        partial void helloChannel(conn c);

        /// <summary>hello: the default effort and model told, when one is set (launchDefaults, client.go,
        /// 4rtofl/Gasho.Hub#208).</summary>
        partial void helloLaunchDefaults(conn c);

        /// <summary>hello: the defaults of the agents that list their models told, when there are some (agent.defaults,
        /// client.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void helloAgentDefaults(conn c);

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

        /// <summary>A gasho-daemon's connection closed, or its device revoked: the requests and commands waiting for its
        /// answer are answered with why (failPending, failCommands, client.go, 4rtofl/Gasho.Hub#208).</summary>
        partial void failMachine(string id, string why);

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
