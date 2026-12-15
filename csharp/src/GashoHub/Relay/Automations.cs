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

    internal static bool isAutomationCommand(string t) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    /// <summary>Checks a command about automations: an error message, or "".</summary>
    internal static string validateAutomationCommand(object? cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    public sealed partial class Hub
    {
        /// <summary>What the audit trail says of a command about automations: automation.runs only reads, and is not
        /// written down.</summary>
        internal string automationSummary(string machine, Dictionary<string, object?> cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");
    }
}
