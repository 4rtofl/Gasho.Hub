// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// How the writes to hub.db the relay goes on without have gone, as go/internal/relay/writes.go (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Relay;

using Gasho.Hub.Db;
using Gasho.Hub.HubLog;

public static partial class relay
{
    /// <summary>How often failing writes to hub.db are logged at most, after the first.</summary>
    internal static readonly TimeSpan writeLogEvery = TimeSpan.FromMinutes(1);

    /// <summary>How the writes the relay goes on without have gone: what it keeps of what passes through it (working
    /// servers as last seen, when a device was last seen, events, notifications and what was read of them, token days).
    /// Lost, they are not missed until the Gasho server restarts, so the relay sends and relays all the same; browsers
    /// are told that writes fail (ServerInfo.dbWriteFailed) until each kind of write that failed works again.
    ///
    /// Each kind (its table) is followed on its own: on a full disk a small UPDATE in place can work while an INSERT,
    /// which takes new pages, fails, and one working says nothing of the other (4rtofl/Gasho.Epic#40).</summary>
    internal sealed class dbWrites
    {
        /// <summary>By table, the writes that fail: until a write of the same table works again.</summary>
        Dictionary<string, failure>? failing;

        // unlogged is the failures since the last line of the log, loggedAt when that line was written, and logged
        // whether one was written since all writes last worked: only then is their working again logged.
        int unlogged;
        long loggedAt;
        bool logged;

        /// <summary>Takes a write of what (its table) that failed at t: the line to log ("" for none), and whether
        /// browsers are to be told (as the writes of a table begin to fail, and with each line of the log).</summary>
        internal (string Line, bool Tell) failed(long t, string what, Exception err)
        {
            failing ??= new(StringComparer.Ordinal);
            bool began = !failing.TryGetValue(what, out var f);
            if (began)
            {
                f = new failure { since = t };
                failing[what] = f;
            }
            f!.at = t;
            // The database's own error, without the statement that QueryError adds: what says enough.
            string e = errors.As<db.QueryError>(err) is { } q ? q.Err : err.Message;
            f.err = jsSlice(e, 300);
            unlogged++;
            if (loggedAt != 0 && t - loggedAt < (long)writeLogEvery.TotalMilliseconds)
            {
                return ("", began);
            }
            string line = $"hub.db: cannot write {what}: {f.err}";
            if (unlogged > 1)
            {
                line += $" ({unlogged} writes failed since the last line)";
            }
            (unlogged, loggedAt, logged) = (0, t, true);
            return (line, true);
        }

        /// <summary>Takes a write of what (its table) that worked: the line to log, and whether browsers are to be told
        /// (the failures are over). The writes of other tables that fail still fail.</summary>
        internal (string Line, bool Tell) worked(string what)
        {
            if (failing is null || !failing.Remove(what))
            {
                return ("", false);
            }
            if (failing.Count > 0)
            {
                return ("", false);
            }
            string line = "";
            if (logged)
            {
                line = "hub.db: writes work again";
                if (unlogged > 0)
                {
                    line += $" ({unlogged} more failed before)";
                }
            }
            (failing, unlogged, logged) = (null, 0, false);
            return (line, true);
        }

        /// <summary>ServerInfo.dbWriteFailed: null while writes work; else since when writes fail (those failing the
        /// longest), and the last failure's time and error.</summary>
        internal Dictionary<string, object?>? info()
        {
            if (failing is null || failing.Count == 0)
            {
                return null;
            }
            long since = 0;
            failure? last = null;
            foreach (string what in failing.Keys.Order(utf8.Order))
            {
                var f = failing[what];
                if (since == 0 || f.since < since)
                {
                    since = f.since;
                }
                if (last is null || f.at > last.at)
                {
                    last = f;
                }
            }
            return new Dictionary<string, object?> { ["since"] = since, ["at"] = last!.at, ["error"] = last.err };
        }
    }

    /// <summary>How the writes of a table fail: since when, and the last failure's time and error.</summary>
    internal sealed class failure
    {
        internal long since, at;
        internal string err = "";
    }

    public sealed partial class Hub
    {
        internal readonly dbWrites writes = new();

        // kept (Relay.cs) takes how a write the relay goes on without went (what: its table).
        partial void keptWrite(string what, Exception? err)
        {
            var (line, tell) = err is not null ? writes.failed(now(), what, err) : writes.worked(what);
            if (line != "")
            {
                hublog.Log(line);
            }
            if (tell)
            {
                try
                {
                    broadcastServer();
                }
                catch (Exception e)
                {
                    hublog.Log($"relay error {e.Message}");
                }
            }
        }
    }
}
