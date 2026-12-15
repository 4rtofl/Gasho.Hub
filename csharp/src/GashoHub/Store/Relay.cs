// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the relay keeps: working servers as last seen, events (hook events, but those of tools, and the records of
// operations), notifications, the tokens of each day, and the names given to worktrees (go/internal/store/relay.go).
// JSON values are as JavaScript has them (as package json decodes them: Dictionary<string, object?>, List<object?>,
// double, string, bool, null; the relay makes long and int too), and are kept as JSON.stringify writes them.

namespace Gasho.Hub.Store;

using System.Globalization;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using static Gasho.Hub.Db.db;

public static partial class store
{
    const long eventTTLMs = 7L * 24 * 3_600_000;
    const long notificationTTLMs = 30L * 24 * 3_600_000;

    /// <summary>Forgets old events and notifications, and codes expired a day ago.</summary>
    public static void Prune(DB ctx, long now)
    {
        foreach (var (sql, before) in (ReadOnlySpan<(string, long)>)[
            ("DELETE FROM events WHERE at < ?", now - eventTTLMs),
            ("DELETE FROM notifications WHERE at < ?", now - notificationTTLMs),
            ("DELETE FROM pairing_codes WHERE expires_at < ?", now - 24 * 3_600_000),
        ])
        {
            Exec(ctx, sql, before);
        }
    }

    /// <summary>JSON.stringify(v): no escaping of &lt;, &gt; and &amp;; null for what cannot be written.</summary>
    static string toJSON(object? v)
    {
        try
        {
            return json.StringifyString(v);
        }
        catch (json.Error)
        {
            return "null";
        }
    }

    /// <summary>The text as JSON, or null when it is not.</summary>
    static object? parseJSON(string text) => json.TryUnmarshal(utf8.Encode(text), out var v) ? v : null;

    /// <summary>A number as JavaScript keeps it in SQLite: a whole number as an integer, else as a float; 0 for what is
    /// not a number.</summary>
    static object bindNumber(object? v)
    {
        double f;
        switch (v)
        {
            case double n:
                f = n;
                break;
            case long n:
                return n;
            case int n:
                return (long)n;
            default:
                return 0L;
        }
        if (f == Math.Truncate(f) && Math.Abs(f) < 9e15)
        {
            return (long)f;
        }
        return f;
    }

    /// <summary>A whole number of a JSON value (0 for none).</summary>
    static long integer(object? v)
    {
        switch (v)
        {
            case double n when n == Math.Truncate(n) && Math.Abs(n) < 9.3e18:
                return (long)n;
            case long n:
                return n;
            case int n:
                return n;
        }
        return 0;
    }

    /// <summary>Keeps a working server as last seen (its sessions as JSON).</summary>
    public static void SaveMachine(DB ctx, Dictionary<string, object?> m)
    {
        string id = m.GetValueOrDefault("id") as string ?? "";
        object? version = m.GetValueOrDefault("daemonVersion") as string;
        if (!m.TryGetValue("sessions", out var sessions))
        {
            sessions = new List<object?>();
        }
        Exec(ctx, """
            INSERT INTO machines (id, last_seen, daemon_version, sessions) VALUES (?, ?, ?, ?)
            		ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen,
            		  daemon_version = excluded.daemon_version, sessions = excluded.sessions
            """,
            id, integer(m.GetValueOrDefault("lastSeen")), version, toJSON(sessions));
    }

    /// <summary>The registered working servers as last seen, all disconnected, by name.</summary>
    public static List<Dictionary<string, object?>> LoadMachines(DB ctx)
    {
        var rows = Select(ctx, """
            SELECT d.id, d.name, m.last_seen, m.daemon_version, m.sessions
            		FROM devices d LEFT JOIN machines m ON m.id = d.id
            		WHERE d.kind = 'machine' AND d.revoked_at IS NULL ORDER BY d.name
            """,
            r => (ID: r.Str("id"), Name: r.Str("name"), LastSeen: r.LongOrNull("last_seen"), DaemonVersion: r.StrOrNull("daemon_version"), Sessions: r.StrOrNull("sessions")));
        var output = new List<Dictionary<string, object?>>(rows.Count);
        foreach (var r in rows)
        {
            var m = new Dictionary<string, object?>
            {
                ["id"] = r.ID,
                ["name"] = r.Name,
                ["connected"] = false,
                ["lastSeen"] = r.LastSeen ?? 0,
                ["sessions"] = new List<object?>(),
            };
            if (r.DaemonVersion is not null)
            {
                m["daemonVersion"] = r.DaemonVersion;
            }
            if (r.Sessions is not null)
            {
                m["sessions"] = parseJSON(r.Sessions);
            }
            if (WorktreeNames(ctx, r.ID) is { } names)
            {
                m["worktreeNames"] = names;
            }
            output.Add(m);
        }
        return output;
    }

    /// <summary>The names given to a working server's worktrees, by folder; null when none is named.</summary>
    public static Dictionary<string, object?>? WorktreeNames(DB ctx, string machine)
    {
        var rows = Select(ctx, "SELECT path, name FROM worktree_names WHERE machine = ? ORDER BY path", r => (Path: r.Str("path"), Name: r.Str("name")), machine);
        if (rows.Count == 0)
        {
            return null;
        }
        var names = new Dictionary<string, object?>(rows.Count);
        foreach (var r in rows)
        {
            names[r.Path] = r.Name;
        }
        return names;
    }

    /// <summary>Names a worktree, or takes its name away ("").</summary>
    public static void SetWorktreeName(DB ctx, string machine, string path, string name)
    {
        if (name == "")
        {
            Exec(ctx, "DELETE FROM worktree_names WHERE machine = ? AND path = ?", machine, path);
            return;
        }
        Exec(ctx, "INSERT INTO worktree_names (machine, path, name) VALUES (?, ?, ?) ON CONFLICT(machine, path) DO UPDATE SET name = excluded.name",
            machine, path, name);
    }

    /// <summary>The UTC day of a time, "YYYY-MM-DD".</summary>
    static string dayOf(long ms) => DateTimeOffset.FromUnixTimeMilliseconds(ms).UtcDateTime.ToString("yyyy-MM-dd", CultureInfo.InvariantCulture);

    /// <summary>The first of the 53 weeks the heatmap can show, as a day in Japan Standard Time.</summary>
    static string firstTokenDay(long now) => dayOf(now + 9 * 3_600_000 - 370L * 24 * 3_600_000);

    /// <summary>The tokens a working server used in a day.</summary>
    public record struct TokenDay(string Day, long Tokens);

    /// <summary>Replaces the totals of these days of a working server, and forgets the days too old to be shown.</summary>
    public static void SaveTokenDays(DB ctx, string machine, IEnumerable<TokenDay> days, long now) => Transaction(ctx, ctx =>
    {
        foreach (var d in days)
        {
            Exec(ctx, "INSERT INTO token_days (machine, day, tokens) VALUES (?, ?, ?) ON CONFLICT(machine, day) DO UPDATE SET tokens = excluded.tokens",
                machine, d.Day, d.Tokens);
        }
        Exec(ctx, "DELETE FROM token_days WHERE day < ?", firstTokenDay(now));
    });

    /// <summary>The last year's tokens per day, by machine, oldest first: [day, tokens] pairs.</summary>
    public static Dictionary<string, object?> TokenDays(DB ctx, long now)
    {
        var rows = Select(ctx, "SELECT machine, day, tokens FROM token_days WHERE day >= ? ORDER BY day",
            r => (Machine: r.Str("machine"), Day: r.Str("day"), Tokens: r.Long("tokens")), firstTokenDay(now));
        var output = new Dictionary<string, object?>();
        foreach (var r in rows)
        {
            if (output.GetValueOrDefault(r.Machine) is not List<object?> list)
            {
                output[r.Machine] = list = [];
            }
            list.Add(new List<object?> { r.Day, r.Tokens });
        }
        return output;
    }

    /// <summary>Keeps a hook event (or an operation's record), as JSON; its at is its time.</summary>
    public static void AddEvent(DB ctx, Dictionary<string, object?> e) =>
        Exec(ctx, "INSERT INTO events (at, data) VALUES (?, ?)", bindNumber(e.GetValueOrDefault("at")), toJSON(e));

    /// <summary>The latest events, oldest first.</summary>
    public static List<object?> RecentEvents(DB ctx, int limit) =>
        reversed(Select<string>(ctx, "SELECT data FROM events ORDER BY at DESC, id DESC LIMIT ?", (long)limit));

    static List<object?> reversed(List<string> rows)
    {
        var output = new List<object?>(rows.Count);
        for (int i = rows.Count - 1; i >= 0; i--)
        {
            output.Add(parseJSON(rows[i]));
        }
        return output;
    }

    // The records of what the Gasho server was asked to do (relayed commands name their events Gasho:...), read through
    // the index events_event: those since a time, and the latest.
    internal const string operationsSince = "SELECT data FROM events WHERE event GLOB 'Gasho:*' AND at >= ? ORDER BY at DESC, id DESC LIMIT ?";
    internal const string latestOperations = "SELECT data FROM events WHERE event GLOB 'Gasho:*' ORDER BY at DESC, id DESC LIMIT ?";

    const long operationsMs = 48L * 3_600_000;
    const long minOperations = 20;
    const long maxOperations = 2000;

    /// <summary>The records of operations of the last 48 hours, or the latest 20 when fewer, oldest first.</summary>
    public static List<object?> RecentOperations(DB ctx, long now)
    {
        var rows = Select<string>(ctx, operationsSince, now - operationsMs, maxOperations);
        if (rows.Count < minOperations)
        {
            rows = Select<string>(ctx, latestOperations, minOperations);
        }
        return reversed(rows);
    }

    /// <summary>The latest 20 records of operations, oldest first: what a screen that counts the instructions from
    /// SentTimes is sent instead of RecentOperations.</summary>
    public static List<object?> LatestOperations(DB ctx) => reversed(Select<string>(ctx, latestOperations, minOperations));

    // The times of the instructions sent from Gasho since a time, the latest first, read from the index events_event
    // alone.
    internal const string sentSince = "SELECT at FROM events WHERE event = 'Gasho:session.input' AND at >= ? ORDER BY at DESC, id DESC LIMIT ?";

    /// <summary>The times of the instructions sent from Gasho (Gasho:session.input) of the last 48 hours, the latest 2000
    /// at most, oldest first: the instructions a screen counted among the records of RecentOperations, without the
    /// records. Empty when there are none.</summary>
    public static List<long> SentTimes(DB ctx, long now)
    {
        var rows = Select<long>(ctx, sentSince, now - operationsMs, maxOperations);
        rows.Reverse();
        return rows;
    }

    /// <summary>Keeps a notification (one with the same id is replaced).</summary>
    public static void AddNotification(DB ctx, Dictionary<string, object?> n)
    {
        string id = n.GetValueOrDefault("id") as string ?? "";
        long read = n.GetValueOrDefault("read") is true ? 1 : 0;
        Exec(ctx, "INSERT OR REPLACE INTO notifications (id, at, read, data) VALUES (?, ?, ?, ?)",
            id, bindNumber(n.GetValueOrDefault("at")), read, toJSON(n));
    }

    /// <summary>The latest notifications, newest first, each with whether it was read.</summary>
    public static List<object?> RecentNotifications(DB ctx, int limit)
    {
        var rows = Select(ctx, "SELECT data, read FROM notifications ORDER BY at DESC LIMIT ?", r => (Data: r.Str("data"), Read: r.Long("read")), (long)limit);
        var output = new List<object?>(rows.Count);
        foreach (var r in rows)
        {
            var n = parseJSON(r.Data);
            if (n is Dictionary<string, object?> m)
            {
                m["read"] = r.Read == 1;
            }
            output.Add(n);
        }
        return output;
    }

    /// <summary>Whether a notification is kept and not read yet.</summary>
    public static bool NotificationUnread(DB ctx, string id)
    {
        var rows = Select<long>(ctx, "SELECT read FROM notifications WHERE id = ?", id);
        return rows.Count > 0 && rows[0] == 0;
    }

    /// <summary>Marks notifications read.</summary>
    public static void MarkRead(DB ctx, IEnumerable<string> ids)
    {
        foreach (var id in ids)
        {
            Exec(ctx, "UPDATE notifications SET read = 1 WHERE id = ?", id);
        }
    }
}
