// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The automations of a working server (4rtofl/Gasho.Epic#251, docs/automations.md): gasho-daemon keeps them and tells
// their list (automations → MachineInfo.automations); a browser pauses or resumes one and reads what they started
// (automation.set, automation.runs), relayed to the gasho-daemon that has them.
//
// go/internal/relay/automations.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    internal const int maxAutomationID = 100;
    internal const int maxAutomationRuns = 500;
    internal const string automationsTooOld = "自動処理を扱えません。gasho-daemon を更新してください。";

    /// <summary>The commands about automations; each answers with command.result.</summary>
    internal static readonly string[] automationCommands = ["automation.set", "automation.runs"];

    internal static bool isAutomationCommand(string t) => oneOf(t, automationCommands);

    /// <summary>Checks a command about automations: an error message, or "".</summary>
    internal static string validateAutomationCommand(object? cmd)
    {
        object? v(string k) => get(cmd, k);
        string id() => idOf(v("id"), maxAutomationID) is not null ? "" : "自動処理の指定が正しくありません。";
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
        }
        return "";
    }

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

    public sealed partial class Hub
    {
        internal static readonly bool automationsTaken = Daemon(static (h, d) => h.onAutomations(d), "automations");

        void onAutomations(DaemonMessage d)
        {
            d.M["automations"] = automationsOf(get(d.Msg, "automations"));
            broadcastMachine(d.Machine);
        }

        /// <summary>What the audit trail says of a command about automations: automation.runs only reads, and is not
        /// written down.</summary>
        internal string automationSummary(string machine, Dictionary<string, object?> cmd)
        {
            if (strOr(cmd.GetValueOrDefault("type")) != "automation.set")
            {
                return "";
            }
            string what = isTrue(cmd.GetValueOrDefault("enabled")) ? "[resume]" : "[pause]";
            string id = jsSlice(strOr(cmd.GetValueOrDefault("id")), maxAutomationID);
            if (automationName(machine, id) is var name && name != "")
            {
                return $"{what} {jsSlice(name, 300)} ({id})";
            }
            return what + " " + id;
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
