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

using System.Text;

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
    internal static string validateAccountCommand(object? cmd)
    {
        object? v(string k) => get(cmd, k);
        string agent() => oneOf(v("agent"), accountAgents) ? "" : "エージェントの指定が正しくありません。";
        string login() => idOf(v("loginId"), maxLoginID) is not null ? "" : "ログインの指定が正しくありません。";
        string account() => idOf(v("account"), maxAccountID) is not null ? "" : "アカウントの指定が正しくありません。";
        switch (strOr(v("type")))
        {
            case "account.login.start":
                return agent();
            case "account.login.code":
                if (login() is var e && e != "")
                {
                    return e;
                }
                if (str(v("code")) is not string code || jsTrim(code) == "")
                {
                    return "コードを入れてください。";
                }
                if (jsLen(code) > maxLoginCode || hasControl(code))
                {
                    return "コードの指定が正しくありません。";
                }
                return "";
            case "account.login.cancel":
                return login();
            case "account.logout" or "account.default.set":
                if (agent() is var wrong && wrong != "")
                {
                    return wrong;
                }
                if (jsEq(v("type"), "account.logout") && defined(v("force")) && !isBool(v("force")))
                {
                    return "force の指定が正しくありません。";
                }
                return account();
            case "account.api.add":
                return apiAddError(cmd);
        }
        return "";
    }

    /// <summary>Checks an API connection to add (account.api.add) as gasho-daemon account add-api does: an error
    /// message, or "". No message tells the key, nor any part of it.</summary>
    internal static string apiAddError(object? cmd)
    {
        object? v(string k) => get(cmd, k);
        if (apiTextOf(v("name"), maxAPIName) is null)
        {
            return $"名前は、制御文字を含まない 1〜{maxAPIName} 文字にしてください。";
        }
        if (str(v("url")) is not string url)
        {
            return "URL が正しくありません。";
        }
        if (apiURLError(url) is var e && e != "")
        {
            return e;
        }
        if (apiTextOf(v("model"), maxAPIModel) is null)
        {
            return $"モデル名は、制御文字を含まない 1〜{maxAPIModel} 文字にしてください。";
        }
        if (v("contextTokens") is var n && defined(n) && (safeInteger(n) is not long tokens || tokens < 1 || tokens > maxAPIContextTokens))
        {
            return $"コンテキストのトークン数は、1〜{maxAPIContextTokens} にしてください。";
        }
        if (!isAPIKey(v("key")))
        {
            return $"API キーは、空白と制御文字を含まない 1〜{maxAPIKey} バイトの 1 行にしてください。";
        }
        return "";
    }

    /// <summary>A name or a model of an API connection: trimmed, 1 to max characters, without control characters; null
    /// otherwise.</summary>
    internal static string? apiTextOf(object? v, int max)
    {
        if (str(v) is not string s)
        {
            return null;
        }
        s = jsTrim(s);
        if (s == "" || jsLen(s) > max || hasControl(s))
        {
            return null;
        }
        return s;
    }

    /// <summary>An API key: trimmed, 1 to maxAPIKey bytes of visible characters.</summary>
    internal static bool isAPIKey(object? v)
    {
        if (str(v) is not string s)
        {
            return false;
        }
        s = jsTrim(s);
        return s != "" && Encoding.UTF8.GetByteCount(s) <= maxAPIKey && !hasControl(s) && !hasSpace(s);
    }

    /// <summary>Checks the URL an API connection's sessions send its key to: https, or http to this machine, a private
    /// address or a Tailscale address; without a user name or password. An error message, or "".</summary>
    internal static string apiURLError(string url)
    {
        url = jsTrim(url);
        const string bad = "URL が正しくありません。";
        if (Encoding.UTF8.GetByteCount(url) > maxAPIURL || hasControl(url) || hasSpace(url))
        {
            return bad;
        }
        bool https = true;
        string rest;
        if (strings.HasPrefix(url, "https://"))
        {
            rest = url["https://".Length..];
        }
        else if (strings.HasPrefix(url, "http://"))
        {
            (https, rest) = (false, url["http://".Length..]);
        }
        else
        {
            return "URL は https:// か http:// で始めてください。";
        }
        string authority = rest;
        if (rest.AsSpan().IndexOfAny("/?#") is var i and >= 0)
        {
            authority = rest[..i];
        }
        if (strings.Contains(authority, "@"))
        {
            return "ユーザー名やパスワードを含む URL は使えません。";
        }
        if (apiHostOf(authority) is not string host)
        {
            return bad;
        }
        if (!https && !isNearHost(host))
        {
            return "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。";
        }
        return "";
    }

    /// <summary>The host of host[:port] (an IPv6 address in brackets), in lowercase; null when it is not one.</summary>
    internal static string? apiHostOf(string authority)
    {
        string host = authority, port = "";
        bool hasPort = false;
        if (strings.HasPrefix(authority, "["))
        {
            string r = authority[1..];
            int end = r.IndexOf(']', StringComparison.Ordinal);
            if (end < 0)
            {
                return null;
            }
            host = r[..end];
            // strings.CutPrefix: what follows the brackets, as it is, when it does not start with a colon.
            string after = r[(end + 1)..];
            (port, hasPort) = strings.HasPrefix(after, ":") ? (after[1..], true) : (after, false);
        }
        else if (authority.LastIndexOf(':') is var i and >= 0)
        {
            (host, port, hasPort) = (authority[..i], authority[(i + 1)..], true);
        }
        if (hasPort && (port == "" || port.Length > 5 || port.AsSpan().ContainsAnyExceptInRange('0', '9')))
        {
            return null;
        }
        host = strings.ToLower(host);
        if (host == "")
        {
            return null;
        }
        if (parseAddr(host) is { Zone: "" })
        {
            return host;
        }
        foreach (char c in host)
        {
            if (!(c is >= 'a' and <= 'z' || c is >= '0' and <= '9' || c == '-' || c == '.'))
            {
                return null;
            }
        }
        return host;
    }

    /// <summary>This machine, a private address, or one of Tailscale's (its addresses, and the names of its MagicDNS).
    /// </summary>
    internal static bool isNearHost(string host)
    {
        if (host == "localhost" || strings.HasSuffix(host, ".localhost") || strings.HasSuffix(host, ".ts.net"))
        {
            return true;
        }
        if (parseAddr(host) is not { } a)
        {
            return false;
        }
        byte[] b = a.Bytes;
        // Unmap: an IPv4 address mapped into IPv6 (::ffff:a.b.c.d) is the IPv4 one.
        if (b.Length == 16 && b.AsSpan(0, 10).IndexOfAnyExcept((byte)0) < 0 && b[10] == 0xff && b[11] == 0xff)
        {
            b = b[12..];
        }
        if (b.Length == 4)
        {
            // Loopback (127.0.0.0/8), private (10.0.0.0/8, 172.16.0.0/12, 192.168.0.0/16), and Tailscale's addresses
            // (100.64.0.0/10).
            return b[0] == 127 || b[0] == 10 || (b[0] == 172 && (b[1] & 0xf0) == 16) || (b[0] == 192 && b[1] == 168) ||
                (b[0] == 100 && (b[1] & 0xc0) == 64);
        }
        // Loopback, unique local (fc00::/7, Tailscale's fd7a:115c:a1e0::/48 among them).
        bool loopback = a.Zone == "" && b.AsSpan(0, 15).IndexOfAnyExcept((byte)0) < 0 && b[15] == 1;
        return loopback || (b[0] & 0xfe) == 0xfc;
    }

    /// <summary>An IP address as Go's net/netip reads it: 4 bytes for IPv4, 16 for IPv6, with its zone.</summary>
    internal readonly record struct netipAddr(byte[] Bytes, string Zone);

    /// <summary>netip.ParseAddr: dotted decimal IPv4 (4 fields of 0 to 255, no leading zero) or IPv6 (with a zone after
    /// %); null for anything else. .NET's IPAddress.TryParse takes more (1, 0x7f.1, 010.0.0.1), so Go's rules are
    /// written here.</summary>
    internal static netipAddr? parseAddr(string s)
    {
        foreach (char c in s)
        {
            switch (c)
            {
                case '.':
                    var ip = new byte[4];
                    return parseIPv4Fields(s, ip, 0) ? new netipAddr(ip, "") : null;
                case ':':
                    return parseIPv6(s);
                case '%':
                    // An IPv6 address's zone without the address.
                    return null;
            }
        }
        return null;
    }

    /// <summary>Reads the 4 fields of a dotted decimal IPv4 address into fields[at..at+4].</summary>
    static bool parseIPv4Fields(string s, byte[] fields, int at)
    {
        int val = 0, pos = 0, digLen = 0;
        for (int i = 0; i < s.Length; i++)
        {
            char c = s[i];
            if (c is >= '0' and <= '9')
            {
                if (digLen == 1 && val == 0)
                {
                    // A field with a leading zero.
                    return false;
                }
                val = val * 10 + (c - '0');
                digLen++;
                if (val > 255)
                {
                    return false;
                }
            }
            else if (c == '.')
            {
                // .1.2.3, 1.2.3. and 1..2.3; 1.2.3.4.5.
                if (i == 0 || i == s.Length - 1 || s[i - 1] == '.' || pos == 3)
                {
                    return false;
                }
                fields[at + pos] = (byte)val;
                pos++;
                val = 0;
                digLen = 0;
            }
            else
            {
                return false;
            }
        }
        if (pos < 3)
        {
            return false;
        }
        fields[at + 3] = (byte)val;
        return true;
    }

    static netipAddr? parseIPv6(string @in)
    {
        string s = @in, zone = "";
        int percent = s.IndexOf('%', StringComparison.Ordinal);
        if (percent >= 0)
        {
            (s, zone) = (s[..percent], s[(percent + 1)..]);
            if (zone == "")
            {
                return null;
            }
        }
        var ip = new byte[16];
        int ellipsis = -1, p = 0;
        if (s.Length >= 2 && s[0] == ':' && s[1] == ':')
        {
            ellipsis = 0;
            p = 2;
            if (p == s.Length)
            {
                return new netipAddr(ip, zone);
            }
        }
        int i = 0;
        while (i < 16)
        {
            int off = 0;
            uint acc = 0;
            for (; p + off < s.Length; off++)
            {
                char c = s[p + off];
                if (c is >= '0' and <= '9')
                {
                    acc = (acc << 4) + (uint)(c - '0');
                }
                else if (c is >= 'a' and <= 'f')
                {
                    acc = (acc << 4) + (uint)(c - 'a' + 10);
                }
                else if (c is >= 'A' and <= 'F')
                {
                    acc = (acc << 4) + (uint)(c - 'A' + 10);
                }
                else
                {
                    break;
                }
                if (off > 3 || acc > 0xffff)
                {
                    return null;
                }
            }
            if (off == 0)
            {
                return null;
            }
            if (p + off < s.Length && s[p + off] == '.')
            {
                // An IPv4 address in the last 32 bits.
                if ((ellipsis < 0 && i != 12) || i + 4 > 16 || !parseIPv4Fields(s[p..], ip, i))
                {
                    return null;
                }
                p = s.Length;
                i += 4;
                break;
            }
            ip[i] = (byte)(acc >> 8);
            ip[i + 1] = (byte)acc;
            i += 2;
            p += off;
            if (p == s.Length)
            {
                break;
            }
            if (s[p] != ':' || p + 1 == s.Length)
            {
                return null;
            }
            p++;
            if (s[p] == ':')
            {
                if (ellipsis >= 0)
                {
                    return null;
                }
                ellipsis = i;
                p++;
                if (p == s.Length)
                {
                    break;
                }
            }
        }
        if (p != s.Length)
        {
            return null;
        }
        if (i < 16)
        {
            if (ellipsis < 0)
            {
                return null;
            }
            int n = 16 - i;
            for (int j = i - 1; j >= ellipsis; j--)
            {
                ip[j + n] = ip[j];
            }
            Array.Clear(ip, ellipsis, n);
        }
        else if (ellipsis >= 0)
        {
            // The :: must stand for one field of zeros at least.
            return null;
        }
        return new netipAddr(ip, zone);
    }

    /// <summary>What account.api.add carries to gasho-daemon: the fields the protocol names, nothing else.</summary>
    internal static Dictionary<string, object?> apiAddCommand(Dictionary<string, object?> cmd)
    {
        var @out = obj(("type", "account.api.add"));
        foreach (string k in apiAddFields)
        {
            if (get(cmd, k) is var v && defined(v))
            {
                @out[k] = v;
            }
        }
        return @out;
    }

    static readonly string[] apiAddFields = ["name", "url", "model", "contextTokens", "key"];

    /// <summary>A message a gasho-daemon answered with, without the secret a command carried (account.api.add's key),
    /// should it have told it back: so that it is not shown, nor relayed.</summary>
    internal static string withoutSecret(string s, string secret)
    {
        if (secret == "")
        {
            return s;
        }
        if (jsTrim(secret) is var k && k != "")
        {
            s = s.Replace(k, "…", StringComparison.Ordinal);
        }
        return s.Replace(secret, "…", StringComparison.Ordinal);
    }

    /// <summary>Checks the account a session is to run with (session.launch, session.fork, session.resume): an error
    /// message, or "". Without one, the session runs with its agent's default account, as before.</summary>
    internal static string sessionAccountError(object? cmd)
    {
        if (get(cmd, "account") is var a && defined(a) && idOf(a, maxAccountID) is null)
        {
            return "アカウントの指定が正しくありません。";
        }
        return "";
    }

    /// <summary>A working server's accounts (MachineAccounts), kept to what is expected; undefined for what is not an
    /// object.</summary>
    internal static object? machineAccountsOf(object? v)
    {
        if (!isObject(v))
        {
            return undefined;
        }
        var kept = new Dictionary<string, object?>(StringComparer.Ordinal);
        foreach (string kind in accountAgents)
        {
            if (agentAccountsOf(get(v, kind)) is var a && defined(a))
            {
                kept[kind] = a;
            }
        }
        return kept;
    }

    /// <summary>One agent's accounts (AgentAccounts): those that are not as expected are left out.</summary>
    internal static object? agentAccountsOf(object? v)
    {
        if (array(get(v, "accounts")) is not { } list || !isObject(v))
        {
            return undefined;
        }
        var accounts = new List<object?>();
        var seen = new HashSet<string>(StringComparer.Ordinal);
        foreach (var a in list)
        {
            var status = get(a, "status");
            if (idOf(get(a, "id"), maxAccountID) is not string id || seen.Contains(id) || !oneOf(status, agentStatuses) ||
                accounts.Count >= maxAccounts)
            {
                continue;
            }
            var account = obj(("id", id), ("status", status), ("default", isTrue(get(a, "default"))));
            if (get(a, "api") is var api && defined(api))
            {
                // An API connection whose api is not as expected is left out, not kept as an account of Claude: it could
                // then be made the default one.
                if (accountAPIOf(api) is not { } keptAPI)
                {
                    continue;
                }
                account["api"] = keptAPI;
                account["default"] = false;
            }
            else
            {
                if (idOf(get(a, "email"), maxEmail) is string email)
                {
                    account["email"] = email;
                }
                if (str(get(a, "plan")) is string plan && isSubscriptionType(plan))
                {
                    account["plan"] = plan;
                }
            }
            seen.Add(id);
            accounts.Add(account);
        }
        var kept = obj(("accounts", accounts));
        if (accountLoginOf(get(v, "login")) is var login && defined(login))
        {
            kept["login"] = login;
        }
        return kept;
    }

    /// <summary>An account's API connection (AgentAccount's api): its name and model only, so that its URL and key do
    /// not get to a browser even if a gasho-daemon sends them; null when it is not as expected.</summary>
    internal static Dictionary<string, object?>? accountAPIOf(object? v)
    {
        if (idOf(get(v, "name"), maxAPIName) is not string name || idOf(get(v, "model"), maxAPIModel) is not string model)
        {
            return null;
        }
        return obj(("name", name), ("model", model));
    }

    /// <summary>A login under way (AccountLogin), kept to what is expected; undefined when it is not as expected.
    /// </summary>
    internal static object? accountLoginOf(object? v)
    {
        if (idOf(get(v, "loginId"), maxLoginID) is not string id)
        {
            return undefined;
        }
        if (str(get(v, "url")) is not string url || !strings.HasPrefix(url, "https://") || jsLen(url) > maxLoginURL ||
            hasSpace(url) || hasControl(url))
        {
            return undefined;
        }
        if (safeInteger(get(v, "startedAt")) is not long startedAt)
        {
            return undefined;
        }
        var login = obj(("loginId", id), ("url", url), ("needsCode", isTrue(get(v, "needsCode"))), ("startedAt", startedAt));
        if (idOf(get(v, "userCode"), maxUserCode) is string code)
        {
            login["userCode"] = code;
        }
        if (str(get(v, "error")) is string e && e != "")
        {
            login["error"] = jsSlice(e, maxLoginError);
        }
        return login;
    }

    /// <summary>A working server's answer to a command about accounts (CommandResult), kept to what is expected: account
    /// is the id of an API connection added (account.api.add). secret is what the command carried that must not be told
    /// back (account.api.add's key), or "".</summary>
    internal static object? accountResultOf(object? r, string secret)
    {
        if (!isObject(r))
        {
            return r;
        }
        var kept = obj(("ok", isTrue(get(r, "ok"))));
        if (str(get(r, "error")) is string e)
        {
            kept["error"] = withoutSecret(e, secret);
        }
        if (accountLoginOf(get(r, "login")) is Dictionary<string, object?> login)
        {
            if (str(get(login, "error")) is string le)
            {
                login["error"] = withoutSecret(le, secret);
            }
            kept["login"] = login;
        }
        if (idOf(get(r, "account"), maxAccountID) is string id && withoutSecret(id, secret) == id)
        {
            kept["account"] = id;
        }
        if (safeInteger(get(r, "stoppedTurns")) is long n && n >= 0)
        {
            kept["stoppedTurns"] = n;
        }
        if (array(get(r, "inUse")) is { } list)
        {
            var inUse = new List<object?>();
            foreach (var x in list)
            {
                if (idOf(x, maxSessionID) is string s)
                {
                    inUse.Add(s);
                }
            }
            kept["inUse"] = inUse;
        }
        return kept;
    }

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

        /// <summary>What the audit trail says of a command about accounts. The code a browser sends to finish a login is
        /// not written down, nor the URL and the key of an API connection added: what the operations log says reaches
        /// every browser and hub.db, and the URL and the key stay on the working server (4rtofl/Gasho.Epic#715, #777).
        /// </summary>
        internal string accountSummary(string machine, Dictionary<string, object?> cmd)
        {
            string agent = strOr(cmd.GetValueOrDefault("agent"));
            string t = strOr(cmd.GetValueOrDefault("type"));
            switch (t)
            {
                case "account.login.start":
                    return "[" + agent + "]";
                case "account.login.code" or "account.login.cancel":
                    return "[login: " + jsSlice(strOr(cmd.GetValueOrDefault("loginId")), maxLoginID) + "]";
                case "account.logout" or "account.default.set":
                    string force = t == "account.logout" && truthy(cmd.GetValueOrDefault("force")) ? " [force]" : "";
                    return $"[{agent}] {accountName(machine, agent, strOr(cmd.GetValueOrDefault("account")))}{force}";
                case "account.api.add":
                    string name = apiTextOf(cmd.GetValueOrDefault("name"), maxAPIName) ?? "";
                    string model = apiTextOf(cmd.GetValueOrDefault("model"), maxAPIModel) ?? "";
                    return $"[api] {name} ({model})";
            }
            return "";
        }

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
