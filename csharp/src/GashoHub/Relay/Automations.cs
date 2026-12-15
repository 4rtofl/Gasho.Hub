// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The automations of a working server (4rtofl/Gasho.Epic#251, docs/automations.md): gasho-daemon keeps them and tells
// their list (automations → MachineInfo.automations); a browser pauses or resumes one and reads what they started
// (automation.set, automation.runs), relayed to the gasho-daemon that has them. The screens call them Reactions
// (4rtofl/Gasho.Epic#823): a browser makes one (a draft, with its conversation's session), renames it or changes its
// emoji, removes it, runs it now and has its conversation's session started again when it is gone (automation.create,
// automation.edit, automation.remove, automation.run, automation.chat), relayed to a gasho-daemon that says
// canReactions.
//
// go/internal/relay/automations.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    internal const int maxAutomationID = 100;
    internal const int maxAutomationRuns = 500;
    internal const int maxAutomationName = 80;
    internal const int maxEmoji = 32;
    internal const int maxRunSummary = 4000;
    internal const string automationsTooOld = "自動処理を扱えません。gasho-daemon を更新してください。";
    internal const string reactionsTooOld = "Reactions を扱えません。gasho-daemon を更新してください。";

    /// <summary>The commands about automations; each answers with command.result.</summary>
    internal static readonly string[] automationCommands =
    [
        "automation.set", "automation.runs", "automation.create", "automation.edit", "automation.remove", "automation.run", "automation.chat",
    ];

    internal static bool isAutomationCommand(string t) => oneOf(t, automationCommands);

    /// <summary>Checks a command about automations: an error message, or "".</summary>
    internal static string validateAutomationCommand(object? cmd)
    {
        object? v(string k) => get(cmd, k);
        string id() => idOf(v("id"), maxAutomationID) is not null ? "" : "自動処理の指定が正しくありません。";
        string name() => str(v("name")) is string s && jsTrim(s) != "" && jsLen(s) <= maxAutomationName && !hasControl(s)
            ? "" : "名前は 1〜80 文字で入れてください。";
        const string wrongEmoji = "絵文字の指定が正しくありません。";
        switch (strOr(v("type")))
        {
            case "automation.set":
                if (id() is var e && e != "")
                {
                    return e;
                }
                if (!isBool(v("enabled")))
                {
                    return "止めるか再開するかの指定が正しくありません。";
                }
                break;
            case "automation.runs":
                if (defined(v("id")) && id() is var wrong && wrong != "")
                {
                    return wrong;
                }
                if (defined(v("limit")) && (safeInteger(v("limit")) is not long n || n < 1 || n > maxAutomationRuns))
                {
                    return "記録の数の指定が正しくありません。";
                }
                break;
            case "automation.create":
                if (name() is var badName && badName != "")
                {
                    return badName;
                }
                if (defined(v("emoji")) && !isEmoji(v("emoji")))
                {
                    return wrongEmoji;
                }
                break;
            case "automation.edit":
                if (id() is var badID && badID != "")
                {
                    return badID;
                }
                if (defined(v("name")) && name() is var renamed && renamed != "")
                {
                    return renamed;
                }
                // null takes the emoji away: the initials of the name are shown in its place.
                if (v("emoji") is var emoji && defined(emoji) && emoji is not null && !isEmoji(emoji))
                {
                    return wrongEmoji;
                }
                break;
            case "automation.remove" or "automation.run" or "automation.chat":
                return id();
        }
        return "";
    }

    /// <summary>One emoji: a string of 1 to maxEmoji UTF-16 units, with no space or control character, that is a flag
    /// (two regional indicators), a keycap ([0-9#*], U+FE0F, U+20E3), or emoji joined by ZWJ, each one followed by its
    /// variation selectors, skin tones and tags. The base of each is in the blocks emoji are in (©, ®, ‼, ⁉,
    /// U+2100–U+2BFF, 〰, 〽, ㊗, ㊙, U+1F000–U+1FAFF): Go has no grapheme clusters nor the Emoji property, and this keeps a
    /// letter, a word and the invisible characters (U+200B and the like) out.</summary>
    internal static bool isEmoji(object? v)
    {
        if (str(v) is not string s || s == "" || jsLen(s) > maxEmoji || hasControl(s) || hasSpace(s))
        {
            return false;
        }
        var rs = new List<int>();
        foreach (var r in s.EnumerateRunes())
        {
            rs.Add(r.Value);
        }
        if (rs.Count == 2 && isRegionalIndicator(rs[0]) && isRegionalIndicator(rs[1]))
        {
            return true;
        }
        if (rs[0] is '#' or '*' or >= '0' and <= '9')
        {
            int rest = 1;
            if (rest < rs.Count && rs[rest] == 0xFE0F)
            {
                rest++;
            }
            return rs.Count - rest == 1 && rs[rest] == 0x20E3;
        }
        bool b = true;
        foreach (int r in rs)
        {
            if (b)
            {
                if (!isEmojiBase(r))
                {
                    return false;
                }
                b = false;
            }
            else if (r == 0x200D)
            {
                b = true;
            }
            else if (!isEmojiExtender(r))
            {
                return false;
            }
        }
        return !b;
    }

    static bool isRegionalIndicator(int r) => r is >= 0x1F1E6 and <= 0x1F1FF;

    static bool isEmojiBase(int r) => r switch
    {
        0xA9 or 0xAE or 0x203C or 0x2049 or 0x3030 or 0x303D or 0x3297 or 0x3299 => true,
        >= 0x2100 and <= 0x2BFF => true,
        >= 0x1F000 and <= 0x1FAFF => !isRegionalIndicator(r) && r is not (>= 0x1F3FB and <= 0x1F3FF),
        _ => false,
    };

    /// <summary>What may follow an emoji in the same one: a variation selector, a skin tone, a tag, the keycap.</summary>
    static bool isEmojiExtender(int r) =>
        r is 0xFE0E or 0xFE0F or 0x20E3 or (>= 0x1F3FB and <= 0x1F3FF) or (>= 0xE0020 and <= 0xE007F);

    /// <summary>The list of automations a gasho-daemon told, without what is not an automation (an object with an id):
    /// the rest is passed on as it is, as repos is.</summary>
    internal static List<object?> automationsOf(object? v)
    {
        var kept = new List<object?>();
        foreach (var a in array(v) ?? [])
        {
            if (idOf(get(a, "id"), maxAutomationID) is not null && isObject(a))
            {
                kept.Add(a);
            }
        }
        return kept;
    }

    /// <summary>A run a gasho-daemon told as it was added or filled in (automationRun), or null for what is not one (an
    /// object with its id and its automation's). It is not kept: the browsers are told it, and read the runs again
    /// through automation.runs. A summary longer than the gasho-daemon may write is cut there; the rest is passed on as
    /// it is.</summary>
    internal static Dictionary<string, object?>? automationRunOf(object? v)
    {
        if (v is not Dictionary<string, object?> run)
        {
            return null;
        }
        if (idOf(get(run, "id"), maxAutomationID) is null)
        {
            return null;
        }
        if (idOf(get(run, "automationId"), maxAutomationID) is null)
        {
            return null;
        }
        if (str(run.GetValueOrDefault("summary")) is string s && jsLen(s) > maxRunSummary)
        {
            run["summary"] = jsSlice(s, maxRunSummary);
        }
        return run;
    }

    public sealed partial class Hub
    {
        internal static readonly bool automationsTaken = Daemon(static (h, d) => h.onAutomations(d), "automations");
        internal static readonly bool automationRunTaken = Daemon(static (h, d) => h.onAutomationRun(d), "automationRun");

        void onAutomations(DaemonMessage d)
        {
            d.M["automations"] = automationsOf(get(d.Msg, "automations"));
            broadcastMachine(d.Machine);
        }

        void onAutomationRun(DaemonMessage d)
        {
            if (automationRunOf(get(d.Msg, "run")) is { } run)
            {
                broadcast(new Dictionary<string, object?> { ["type"] = "automationRun", ["machine"] = d.Machine, ["run"] = run });
            }
        }

        /// <summary>What the audit trail says of a command about automations: automation.runs only reads, and is not
        /// written down.</summary>
        internal string automationSummary(string machine, Dictionary<string, object?> cmd)
        {
            string id = jsSlice(strOr(cmd.GetValueOrDefault("id")), maxAutomationID);
            string named(string what) =>
                automationName(machine, id) is var name && name != "" ? $"{what} {jsSlice(name, 300)} ({id})" : what + " " + id;
            string emoji()
            {
                if (!cmd.TryGetValue("emoji", out var e))
                {
                    return "";
                }
                if (e is null)
                {
                    return " [emoji: none]";
                }
                return " [emoji: " + jsSlice(strOr(e), maxEmoji) + "]";
            }
            switch (strOr(cmd.GetValueOrDefault("type")))
            {
                case "automation.set":
                    return named(isTrue(cmd.GetValueOrDefault("enabled")) ? "[resume]" : "[pause]");
                case "automation.create":
                    return "[create] " + jsSlice(strOr(cmd.GetValueOrDefault("name")), 300) + emoji();
                case "automation.edit":
                {
                    string renamed = str(cmd.GetValueOrDefault("name")) is string n ? " [name: " + jsSlice(n, 300) + "]" : "";
                    return named("[edit]") + renamed + emoji();
                }
                case "automation.remove":
                    return named("[remove]");
                case "automation.run":
                    return named("[run]");
                case "automation.chat":
                    return named("[chat]");
            }
            return "";
        }

        /// <summary>The name of an automation the working server told, or "".</summary>
        string automationName(string machine, string id)
        {
            foreach (var a in array(get(machines.GetValueOrDefault(machine), "automations")) ?? [])
            {
                if (get(a, "id") is string s && s == id)
                {
                    return strOr(get(a, "name"));
                }
            }
            return "";
        }
    }
}
