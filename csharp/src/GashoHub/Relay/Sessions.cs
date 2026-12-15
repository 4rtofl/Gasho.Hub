// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A working server's sessions, as go/internal/relay/sessions.go (4rtofl/Gasho.Hub#208).
//
// A gasho-daemon sends its whole list of sessions whenever one of them changed: while Claude works, mostly the tokens a
// session used. Browsers that said they take it (features: "machine.sessions") are told only the sessions that
// changed; the rest (an older screen, the apps) get the whole machine as before. Each list taken bumps the machine's
// sessionsSeq, which machine and machine.sessions carry: a browser that finds one missing asks for the machine again
// (machine.get). docs/sessions.md.

namespace Gasho.Hub.Relay;

using Gasho.Hub.HubLog;
using Gasho.Hub.Store;

public static partial class relay
{
    internal sealed partial class conn
    {
        /// <summary>The browser said it takes machine.sessions.</summary>
        internal bool sessionDiffs;
    }

    public sealed partial class Hub
    {
        /// <summary>How many sessions each working server last told were left out (sessionsOf).</summary>
        internal readonly Dictionary<string, int> leftOutSessions = new(StringComparer.Ordinal);

        internal static readonly bool sessionsTaken = Daemon(static (h, d) => h.onSessions(d), "sessions");

        void onSessions(DaemonMessage d)
        {
            if (sessionsOf(d.Msg.GetValueOrDefault("sessions")) is not var (sessions, leftOut))
            {
                return;
            }
            // A working server tells its sessions again on every change: the same left out are logged once.
            if (leftOut != leftOutSessions.GetValueOrDefault(d.Machine))
            {
                if (leftOut > 0)
                {
                    hublog.Log($"{strOr(d.M.GetValueOrDefault("name"))}: left out {leftOut} session(s) without the fields a session must have");
                }
                leftOutSessions[d.Machine] = leftOut;
            }
            takeSessions(d.Machine, d.M, sessions);
            forgetEndedScreenSessions(d.Machine);
        }

        // New: what an earlier gasho-hub kept is told to browsers while the working server is offline.
        partial void keptMachine(Dictionary<string, object?> m)
        {
            var (sessions, leftOut) = sessionsOf(m.GetValueOrDefault("sessions")) ?? ([], 0);
            if (leftOut > 0)
            {
                hublog.Log($"{strOr(m.GetValueOrDefault("name"))}: left out {leftOut} kept session(s) without the fields a session must have");
            }
            m["sessions"] = sessions;
        }

        partial void machineRemoved(string id) => leftOutSessions.Remove(id);

        /// <summary>Keeps a working server's list and tells the browsers what changed. A list that changed only in the
        /// tokens is not written to hub.db: the copy there is what is shown while the working server is offline, and the
        /// next write (another change, or the gasho-daemon going away) brings it up to date.</summary>
        internal void takeSessions(string id, Dictionary<string, object?> m, List<object?> list)
        {
            var before = array(m.GetValueOrDefault("sessions")) ?? [];
            withWork(before, list, now());
            var (changed, ids, same, tokensOnly) = sessionChanges(before, list);
            if (same)
            {
                return;
            }
            m["sessions"] = list;
            m["sessionsSeq"] = sessionsSeq(m) + 1;
            if (!tokensOnly)
            {
                kept("machines", () => store.SaveMachine(ctx, m));
            }
            byte[]? whole = null, diff = null;
            foreach (var c in clients)
            {
                if (!c.sessionDiffs)
                {
                    whole ??= encode(new Dictionary<string, object?> { ["type"] = "machine", ["machine"] = m });
                    sendBytes(c, whole);
                    continue;
                }
                diff ??= encode(new Dictionary<string, object?>
                {
                    ["type"] = "machine.sessions",
                    ["machine"] = id,
                    ["seq"] = m["sessionsSeq"],
                    ["ids"] = ids,
                    ["sessions"] = changed,
                });
                sendBytes(c, diff);
            }
        }
    }

    internal static long sessionsSeq(Dictionary<string, object?> m) => m.GetValueOrDefault("sessionsSeq") is long n ? n : 0;

    /// <summary>Compares a list of sessions with the one before: the sessions added or changed, every session's id in
    /// the list's order, whether nothing changed, and whether only tokens and tokenHours did.</summary>
    internal static (List<object?> Changed, List<object?> IDs, bool Same, bool TokensOnly) sessionChanges(List<object?> before, List<object?> after)
    {
        var old = new Dictionary<string, object?>(before.Count, StringComparer.Ordinal);
        foreach (var s in before)
        {
            old[strOr(get(s, "sessionId"))] = s;
        }
        List<object?> changed = [], ids = new(after.Count);
        bool sameIDs = before.Count == after.Count;
        bool tokensOnly = true;
        for (int i = 0; i < after.Count; i++)
        {
            var s = after[i];
            string sid = strOr(get(s, "sessionId"));
            ids.Add(sid);
            if (sameIDs && strOr(get(before[i], "sessionId")) != sid)
            {
                sameIDs = false;
            }
            bool known = old.TryGetValue(sid, out var prev);
            if (known && encode(prev).AsSpan().SequenceEqual(encode(s)))
            {
                continue;
            }
            changed.Add(s);
            if (!known || !encode(withoutTokens(prev)).AsSpan().SequenceEqual(encode(withoutTokens(s))))
            {
                tokensOnly = false;
            }
        }
        bool same = sameIDs && changed.Count == 0;
        return (changed, ids, same, sameIDs && tokensOnly);
    }

    static object? withoutTokens(object? s)
    {
        if (s is not Dictionary<string, object?> m)
        {
            return s;
        }
        m = clone(m);
        m.Remove("tokens");
        m.Remove("tokenHours");
        return m;
    }

    /// <summary>Marks each session of a list that is at work (busy, or waiting for an answer: the same work goes on)
    /// with when its work started and the tokens it had written then (work: startedAt, outputTokens), as the list before
    /// had it, or from now for a session that was not at work. Every browser is so told the same start, whenever it
    /// connects, and through a restart of gasho-hub (the list kept in hub.db). A session without tokens is told none:
    /// Claude Code's are not counted yet, and the count from then would take in the earlier work's; Codex's are what its
    /// thread gained since gasho-daemon follows it, none until it reports some. docs/sessions.md.</summary>
    internal static void withWork(List<object?> before, List<object?> after, long at)
    {
        var old = new Dictionary<string, object?>(before.Count, StringComparer.Ordinal);
        foreach (var s in before)
        {
            old[strOr(get(s, "sessionId"))] = s;
        }
        foreach (var s in after)
        {
            if (s is not Dictionary<string, object?> m)
            {
                continue;
            }
            string status = strOr(m.GetValueOrDefault("status"));
            if (status != "busy" && status != "waiting")
            {
                m.Remove("work");
                continue;
            }
            var w = get(old.GetValueOrDefault(strOr(m.GetValueOrDefault("sessionId"))), "work");
            if (isObject(w))
            {
                m["work"] = w;
                continue;
            }
            var work = new Dictionary<string, object?> { ["startedAt"] = at };
            if (safeInteger(get(get(m, "tokens"), "output")) is { } output)
            {
                work["outputTokens"] = output;
            }
            else if (m.GetValueOrDefault("agent") is "codex")
            {
                work["outputTokens"] = 0L;
            }
            m["work"] = work;
        }
    }
}
