// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The accounts of Claude, Codex and Antigravity on a working server (4rtofl/Gasho.Epic#161, #777): the commands that log
// in, log out, choose the default one and add an API connection, and what the relay keeps of the accounts a gasho-daemon
// tells (capabilities → MachineInfo). Only the fields the protocol names are kept, so that nothing else a gasho-daemon
// sends (a token above all) gets to a browser.
//
// go/internal/relay/accounts.go.

namespace Gasho.Hub.Relay;

public static partial class relay
{
    internal const int maxAccounts = 20;
    internal const int maxAccountID = 100;
    internal const int maxLoginID = 100;
    internal const int maxEmail = 320;
    internal const int maxLoginURL = 2048;
    internal const int maxUserCode = 100;
    internal const int maxLoginError = 1000;
    internal const int maxLoginCode = 1000;
    internal const int maxAPIName = 64;
    internal const int maxAPIModel = 200;
    internal const string accountsTooOld = "アカウントを扱えません。gasho-daemon を更新してください。";

    /// <summary>Why a command about Antigravity's accounts is refused for a gasho-daemon that does not say
    /// canManageAntigravityAccounts (the Beta feature unified-accounts, 4rtofl/Gasho.Epic#777).</summary>
    internal const string antigravityAccountsTooOld = "Antigravity のアカウントを扱えません。gasho-daemon を更新してください。";

    /// <summary>Why account.api.add is refused for a gasho-daemon that does not say canAddApiAccount.</summary>
    internal const string addAPITooOld = "API 接続を登録できません。gasho-daemon を更新してください。";

    // What account.api.add may carry, as gasho-daemon account add-api checks it (Gasho.Daemon's accounts/api.rs).
    internal const int maxAPIURL = 2048;
    internal const int maxAPIKey = 4096;
    internal const long maxAPIContextTokens = 100_000_000;

    /// <summary>The agents whose accounts Gasho handles. Antigravity's are handled by a gasho-daemon that says
    /// canManageAntigravityAccounts (4rtofl/Gasho.Epic#777); an older one leaves agy's own login alone.</summary>
    internal static readonly string[] accountAgents = ["claude", "codex", "antigravity"];

    /// <summary>The agents whose usage Gasho reads, account by account: Antigravity's is not read (4rtofl/Gasho.Epic#777
    /// leaves the usage as it was).</summary>
    internal static readonly string[] usageAgents = ["claude", "codex"];

    /// <summary>The commands about accounts; each answers with command.result.</summary>
    internal static readonly string[] accountCommands =
    [
        "account.login.start", "account.login.code", "account.login.cancel", "account.logout", "account.default.set",
        "account.api.add",
    ];

    internal static bool isAccountCommand(string t) => oneOf(t, accountCommands);

    /// <summary>A string of 1 to max characters without control characters; null otherwise.</summary>
    internal static string? idOf(object? v, int max) =>
        str(v) is string s && s != "" && jsLen(s) <= max && !hasControl(s) ? s : null;

    /// <summary>Checks a command about accounts: an error message, or "".</summary>
    internal static string validateAccountCommand(object? cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    /// <summary>What account.api.add carries to gasho-daemon: the fields the protocol names, nothing else.</summary>
    internal static Dictionary<string, object?> apiAddCommand(Dictionary<string, object?> cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    /// <summary>Checks the account a session is to run with (session.launch, session.fork, session.resume): an error
    /// message, or "". Without one, the session runs with its agent's default account, as before.</summary>
    internal static string sessionAccountError(object? cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    /// <summary>A working server's accounts (MachineAccounts), kept to what is expected; undefined for what is not an
    /// object.</summary>
    internal static object? machineAccountsOf(object? v) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    /// <summary>A working server's answer to a command about accounts (CommandResult), kept to what is expected: account
    /// is the id of an API connection added (account.api.add). secret is what the command carried that must not be told
    /// back (account.api.add's key), or "".</summary>
    internal static object? accountResultOf(object? r, string secret) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

    public sealed partial class Hub
    {
        /// <summary>The error for a command that makes an API connection the default account, or "": the default account
        /// is what Gasho reads the plan's usage and Claude Code's state with (4rtofl/Gasho.Epic#715).</summary>
        internal string cannotSetDefault(string machine, Dictionary<string, object?> cmd)
        {
            if (strOr(cmd.GetValueOrDefault("type")) != "account.default.set" ||
                !defined(apiOf(machine, strOr(cmd.GetValueOrDefault("agent")), strOr(cmd.GetValueOrDefault("account")))))
            {
                return "";
            }
            return "API 接続は、既定のアカウントにできません。";
        }

        /// <summary>The error for a session asked to run with an account on a working server whose gasho-daemon cannot
        /// choose one for the session's agent, or "". Such a gasho-daemon would start the session with the default
        /// account. A conversation opened again (session.resume) is taken as Claude Code's: the command does not say its
        /// agent, and gasho-daemon refuses an account it cannot choose for Codex's.</summary>
        internal string cannotPickAccount(string machine, Dictionary<string, object?> cmd)
        {
            string t = strOr(cmd.GetValueOrDefault("type"));
            if (!defined(get(cmd, "account")) || (t != "session.launch" && t != "session.fork" && t != "session.resume"))
            {
                return "";
            }
            string agent = strOr(cmd.GetValueOrDefault("agent"));
            if (t == "session.fork")
            {
                agent = strOr(get(session(machine, cmd.GetValueOrDefault("sessionId")), "agent"));
            }
            bool can(string k) => truthy(get(machines.GetValueOrDefault(machine), k));
            switch (agent)
            {
                case "antigravity":
                    if (can("canPickAntigravityAccount"))
                    {
                        return "";
                    }
                    return "この working server では、Antigravity のセッションのアカウントを選べません。gasho-daemon を更新してください。";
                case "" or "claude":
                    if (can("canPickAccount"))
                    {
                        return "";
                    }
                    return "この working server では、Claude Code のセッションのアカウントを選べません。gasho-daemon を更新してください。";
                case "codex":
                    if (can("canPickCodexAccount"))
                    {
                        return "";
                    }
                    return "この working server では、Codex のセッションのアカウントを選べません。gasho-daemon を更新してください。";
            }
            return agentNames.GetValueOrDefault(agent, "") + " のセッションでは、アカウントを選べません。";
        }

        /// <summary>What the audit trail says of a command about accounts.</summary>
        internal string accountSummary(string machine, Dictionary<string, object?> cmd) => throw new NotImplementedException("4rtofl/Gasho.Hub#214");

        /// <summary>How the audit trail names an account: its e-mail address, or the name of its API connection, and its
        /// id; or its id alone.</summary>
        internal string accountName(string machine, string agent, string id)
        {
            id = jsSlice(id, maxAccountID);
            if (accountEmail(machine, agent, id) is var email && email != "")
            {
                return $"{email} ({id})";
            }
            if (strOr(get(apiOf(machine, agent, id), "name")) is var name && name != "")
            {
                return $"{name} ({id})";
            }
            return id;
        }

        /// <summary>What the audit trail says of the account a session is to run with, or "".</summary>
        internal string sessionAccountSummary(string machine, string agent, Dictionary<string, object?> cmd)
        {
            if (str(cmd.GetValueOrDefault("account")) is not string id || id == "")
            {
                return "";
            }
            if (agent == "")
            {
                agent = "claude";
            }
            return "[account: " + accountName(machine, agent, id) + "]";
        }

        /// <summary>The e-mail address of an account the working server told, or "".</summary>
        internal string accountEmail(string machine, string agent, string id) => strOr(get(account(machine, agent, id), "email"));

        /// <summary>The API connection (AgentAccount's api) of an account the working server told, or undefined.</summary>
        internal object? apiOf(string machine, string agent, string id) => get(account(machine, agent, id), "api");

        /// <summary>An account the working server told, as it was kept, or undefined.</summary>
        internal object? account(string machine, string agent, string id)
        {
            foreach (var a in array(get(get(get(machines.GetValueOrDefault(machine), "accounts"), agent), "accounts")) ?? [])
            {
                if (get(a, "id") is string s && s == id)
                {
                    return a;
                }
            }
            return undefined;
        }
    }
}
