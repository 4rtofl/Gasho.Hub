// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The plan usage of the working servers' accounts (usage.get → machine.usage), kept in memory, also while a working
// server is offline. Without agent and account it is that of Claude Code's default account, as before the accounts
// (4rtofl/Gasho.Epic#500): the snapshot has those only, and every browser is told them. Those of the other accounts go
// to the browsers that asked for one (conn.accountUsage), since an older one would take them for the default's.
//
// go/internal/relay/usage.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    internal const string accountUsageTooOld = "この working server では、アカウントごとの使用量を読めません。gasho-daemon を更新してください。";

    /// <summary>Whose usage: an account of an agent of a working server; account "" is the agent's default account.
    /// </summary>
    internal readonly record struct usageKey(string machine, string agent, string account)
    {
        internal bool isDefault() => agent == "claude" && account == "";

        /// <summary>What usage.get and machine.usage say of whose usage it is: nothing for the default account of Claude
        /// Code.</summary>
        internal Dictionary<string, object?> fields(Dictionary<string, object?> m)
        {
            if (!isDefault())
            {
                m["agent"] = agent;
                if (account != "")
                {
                    m["account"] = account;
                }
            }
            return m;
        }
    }

    /// <summary>The usage that usage.get, or gasho-daemon's answer, names; null when agent or account is not as
    /// expected.</summary>
    internal static usageKey? usageKeyOf(string machine, object? agent, object? account)
    {
        var k = new usageKey(machine, "claude", "");
        if (defined(agent))
        {
            if (!oneOf(agent, usageAgents))
            {
                return null;
            }
            k = k with { agent = (string)agent! };
        }
        if (defined(account))
        {
            if (idOf(account, maxAccountID) is not string id)
            {
                return null;
            }
            k = k with { account = id };
        }
        return k;
    }

    /// <summary>The field of MachineUsage that holds the agent's limits.</summary>
    internal static string usageField(usageKey k) => k.agent == "codex" ? "codex" : "usage";

    static readonly string[] codexWindows = ["primary", "secondary"];

    /// <summary>Whether Codex's usage limits (CodexLimits) have what the browsers read of them.</summary>
    internal static bool isCodexLimits(object? v)
    {
        if (!isObject(v))
        {
            return false;
        }
        if (number(get(v, "at")) is null)
        {
            return false;
        }
        foreach (string k in codexWindows)
        {
            var w = get(v, k);
            if (!defined(w))
            {
                continue;
            }
            if (!isWindow(w))
            {
                return false;
            }
            if (get(w, "minutes") is var m && defined(m) && finite(m) is null)
            {
                return false;
            }
        }
        if (get(v, "plan") is var p && defined(p) && idOf(p, 40) is null)
        {
            return false;
        }
        return true;
    }

    internal sealed partial class conn
    {
        /// <summary>The browser asked for the usage of an account (usage.get with agent or account), so it reads
        /// machine.usage with agent and account: it is told those of every account.</summary>
        internal bool accountUsage;
    }

    public sealed partial class Hub
    {
        /// <summary>What is known of each account's usage; the reads under way (their generation, h.timers); when each
        /// was last answered (Unix ms).</summary>
        internal readonly Dictionary<usageKey, Dictionary<string, object?>> usage = new();
        internal readonly Dictionary<usageKey, ulong> usageReads = new();
        internal readonly Dictionary<usageKey, long> usageAnswered = new();

        internal static readonly bool usageTaken = Daemon(static (h, d) => h.usageRead(d.Machine, d.Msg), "usage");
        internal static readonly bool usageGetTaken = Client(static (h, m) => h.onUsageGet(m.Conn, m.Msg), "usage.get");

        void onUsageGet(conn c, Dictionary<string, object?> msg)
        {
            var machine = str(get(msg, "machine"));
            var maxAge = number(get(msg, "maxAgeMs"));
            var k = usageKeyOf(machine ?? "", get(msg, "agent"), get(msg, "account"));
            if (machine is not null && maxAge is double age && k is usageKey key)
            {
                if (!key.isDefault())
                {
                    c.accountUsage = true;
                }
                readUsage(c, key, age);
            }
        }

        /// <summary>The usage of the working servers' default accounts of Claude Code, by machine (snapshot).</summary>
        partial void defaultUsage(ref object? usage)
        {
            var @out = new Dictionary<string, object?>(StringComparer.Ordinal);
            foreach (var (k, u) in this.usage)
            {
                if (k.isDefault())
                {
                    @out[k.machine] = u;
                }
            }
            usage = @out;
        }

        /// <summary>Asks a working server to read the usage of an account again, unless what is known is younger than
        /// maxAgeMs or a read is under way. A browser that asks for an account other than the default is told what is
        /// known of it when no read starts, and why it cannot be read on a gasho-daemon that cannot.</summary>
        internal void readUsage(conn asker, usageKey k, double maxAgeMs)
        {
            bool has = usage.TryGetValue(k, out var known);
            void told()
            {
                if (has && !k.isDefault())
                {
                    send(asker, k.fields(obj(("type", "machine.usage"), ("machine", k.machine), ("usage", known))));
                }
            }
            if (!daemons.TryGetValue(k.machine, out var daemon))
            {
                told();
                return;
            }
            var m = machines.GetValueOrDefault(k.machine);
            if (!k.isDefault() && !truthy(get(m, "canReadAccountUsage")))
            {
                send(asker, k.fields(obj(("type", "machine.usage"), ("machine", k.machine), ("usage", obj(("error", accountUsageTooOld))))));
                return;
            }
            if (usageReads.ContainsKey(k) || !truthy(get(m, "canReadUsage")))
            {
                told();
                return;
            }
            double maxAge = maxAgeMs;
            if (has && truthy(get(known, "error")))
            {
                maxAge = Math.Min(maxAgeMs, 60_000);
            }
            if (usageAnswered.TryGetValue(k, out long answered) && (double)(now() - answered) < Math.Max(maxAge, 0))
            {
                told();
                return;
            }
            timers++;
            ulong generation = timers;
            after(UsageWait, () => usageTimedOut(k, generation));
            usageReads[k] = generation;
            var reading = known is not null ? clone(known) : new Dictionary<string, object?>(StringComparer.Ordinal);
            reading["reading"] = true;
            usage[k] = reading;
            broadcastUsage(k, reading);
            send(daemon, k.fields(obj(("type", "usage.get"))));
        }

        void usageTimedOut(usageKey k, ulong generation)
        {
            if (!usageReads.TryGetValue(k, out ulong g) || g != generation)
            {
                return;
            }
            usageReads.Remove(k);
            usageAnswered[k] = now();
            setUsage(k, obj((usageField(k), lastRead(k)), ("error", "使用量の上限を、時間内に読めませんでした。")));
        }

        /// <summary>Takes a working server's answer to usage.get: the usage limits of the account it names, or why they
        /// could not be read. Claude Code's are in usage (PlanUsage), Codex's in codex (CodexLimits).</summary>
        internal void usageRead(string id, Dictionary<string, object?> msg)
        {
            if (usageKeyOf(id, get(msg, "agent"), get(msg, "account")) is not usageKey k)
            {
                return;
            }
            usageAnswered[k] = now();
            string field = usageField(k);
            var read = get(msg, field);
            if ((field == "codex" && isCodexLimits(read)) || (field == "usage" && isPlanUsage(read)))
            {
                setUsage(k, new Dictionary<string, object?>(StringComparer.Ordinal) { [field] = read });
                return;
            }
            string message = "使用量の上限を読めませんでした。";
            if (str(get(msg, "error")) is string e)
            {
                message = jsSlice(e, 300);
            }
            setUsage(k, obj((field, lastRead(k)), ("error", message)));
        }

        /// <summary>The limits last read of the account, or undefined.</summary>
        object? lastRead(usageKey k)
        {
            if (get(usage.GetValueOrDefault(k), usageField(k)) is var u && truthy(u))
            {
                return u;
            }
            return undefined;
        }

        /// <summary>Tells the browsers what is known of the usage of an account; a read under way is over.</summary>
        void setUsage(usageKey k, Dictionary<string, object?> usage)
        {
            usageReads.Remove(k);
            usage.Remove("reading");
            this.usage[k] = usage;
            broadcastUsage(k, usage);
        }

        void broadcastUsage(usageKey k, object? usage)
        {
            var msg = k.fields(obj(("type", "machine.usage"), ("machine", k.machine), ("usage", usage)));
            if (k.isDefault())
            {
                broadcast(msg);
                return;
            }
            byte[] text = encode(msg);
            foreach (var c in clients)
            {
                if (c.accountUsage)
                {
                    sendBytes(c, text);
                }
            }
        }

        /// <summary>A gasho-daemon's connection closed: a read under way will not be answered; what was read stays,
        /// shown as of its time (onDaemonClose, daemon.go).</summary>
        partial void usageDaemonClosed(string id)
        {
            foreach (var k in usageReads.Keys.ToList())
            {
                if (k.machine == id)
                {
                    var known = usage.TryGetValue(k, out var u) ? clone(u) : new Dictionary<string, object?>(StringComparer.Ordinal);
                    setUsage(k, known);
                }
            }
        }

        /// <summary>Forgets the usage of a working server's accounts (it was removed).</summary>
        partial void forgetUsage(string id)
        {
            foreach (var k in usage.Keys.ToList())
            {
                if (k.machine == id)
                {
                    usage.Remove(k);
                }
            }
            foreach (var k in usageReads.Keys.ToList())
            {
                if (k.machine == id)
                {
                    usageReads.Remove(k);
                }
            }
            foreach (var k in usageAnswered.Keys.ToList())
            {
                if (k.machine == id)
                {
                    usageAnswered.Remove(k);
                }
            }
        }
    }
}
