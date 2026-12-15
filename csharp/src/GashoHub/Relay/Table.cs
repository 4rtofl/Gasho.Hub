// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The registration table of the relay: which function takes each type of message, from gasho-daemons and from
// browsers. In Go, onDaemonMessage (daemon.go) and onClientMessage (client.go) are one switch each; here, each feature
// registers the types it takes from its own file, and the skeleton (Daemon.cs, Client.cs) looks the type up after
// what the switch did before it (the hello first, the machine known, lastSeen; the browser known).
//
// How a feature adds its types, in its own file, with nothing else to change:
//
//     public sealed partial class Hub
//     {
//         internal static readonly bool memoryTaken = Daemon(static (h, d) => h.onMemory(d), "memory");
//         internal static readonly bool dirAndFileTaken = Daemon(static (h, d) => h.onDirOrFile(d), "dir", "file");
//         internal static readonly bool notificationReadTaken = Client(static (h, m) => h.onNotificationRead(m), "notification.read");
//
//         void onMemory(DaemonMessage d) { ... }
//     }
//
// - The field is what registers it: static fields are set as the type is first used, before any message is looked up
//   (the tables are static fields too). Its name says what it registers; it is internal, so that it is not taken for
//   a field left unread.
// - A type is registered once: a second registration of it throws as Hub is first used, which every test of the relay
//   finds.
// - A handler is run by the event loop, as the case of Go's switch was: it reads and changes the relay's state, sends
//   (send, broadcast, close), and throws for what Go returned as an error (logged as "relay error ...", the relay
//   goes on).
// - What a browser sends that no feature registered goes to clientCommand (client.go, 4rtofl/Gasho.Hub#208): the
//   commands relayed to a working server, as Go's default case. What a gasho-daemon sends that none registered is
//   dropped, as in Go.
//
// What a feature does at a step of the skeleton (New, hello, the snapshot, a connection closed, a device revoked) is
// not a type of message: the skeleton calls a partial method there, in the order Go does it, and the feature writes
// the method in its own file (`partial void helloChannel(conn c) { ... }`). One not written does nothing. Each says
// which Go function it is and which work writes it.

namespace Gasho.Hub.Relay;

using Gasho.Hub.Json;

public static partial class relay
{
    /// <summary>A message from a gasho-daemon said hello: its connection, its type, its machine (id, and what the relay
    /// knows of it: lastSeen is set already), the message, and for transcript.page and terminal.output, the message as
    /// it came (raw: the rest of Msg is not decoded).</summary>
    internal readonly record struct DaemonMessage(
        conn Conn,
        string Type,
        string Machine,
        Dictionary<string, object?> M,
        Dictionary<string, object?> Msg,
        Dictionary<string, json.RawMessage>? Raw);

    /// <summary>A message from a browser: its connection, its type and the message.</summary>
    internal readonly record struct ClientMessage(conn Conn, string Type, Dictionary<string, object?> Msg)
    {
        /// <summary>The message's requestId, when it is a string of 1 to 100 UTF-16 units; null otherwise (client.go's
        /// requestID).</summary>
        internal string? RequestID() =>
            Msg.GetValueOrDefault("requestId") is string r && r != "" && jsLen(r) <= 100 ? r : null;
    }

    internal delegate void DaemonHandler(Hub h, DaemonMessage d);

    internal delegate void ClientHandler(Hub h, ClientMessage m);

    public sealed partial class Hub
    {
        static Dictionary<string, DaemonHandler>? daemonTable;
        static Dictionary<string, ClientHandler>? clientTable;

        /// <summary>Registers f as what takes these types of message from gasho-daemons. Always true: it is called to set
        /// a static field.</summary>
        internal static bool Daemon(DaemonHandler f, params string[] types)
        {
            daemonTable ??= new Dictionary<string, DaemonHandler>(StringComparer.Ordinal);
            foreach (string t in types)
            {
                if (t == "hello" || !daemonTable.TryAdd(t, f))
                {
                    throw new InvalidOperationException($"relay: the gasho-daemon's {t} is registered twice");
                }
            }
            return true;
        }

        /// <summary>Registers f as what takes these types of message from browsers. Always true: it is called to set a
        /// static field.</summary>
        internal static bool Client(ClientHandler f, params string[] types)
        {
            clientTable ??= new Dictionary<string, ClientHandler>(StringComparer.Ordinal);
            foreach (string t in types)
            {
                if (!clientTable.TryAdd(t, f))
                {
                    throw new InvalidOperationException($"relay: the browser's {t} is registered twice");
                }
            }
            return true;
        }

        /// <summary>The types registered, for the tests: (from gasho-daemons, from browsers).</summary>
        internal static (IReadOnlyCollection<string> Daemon, IReadOnlyCollection<string> Client) registered() =>
            ((IReadOnlyCollection<string>?)daemonTable?.Keys ?? [], (IReadOnlyCollection<string>?)clientTable?.Keys ?? []);
    }
}
