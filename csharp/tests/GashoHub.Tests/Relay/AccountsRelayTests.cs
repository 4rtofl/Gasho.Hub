// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/accounts_relay_test.go: the commands about accounts and the usage of each account, through the
// relay. They wait for the commands relayed and the capabilities of a gasho-daemon (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.HubLog;
using Gasho.Hub.Store;

/// <summary>The tests that read what gasho-hub logs: one at a time, as the log is one for the process.</summary>
static class hubLog
{
    internal const string Collection = "hub log";
}

[Collection(hubLog.Collection)]
public sealed class AccountsRelayTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestCommandsAboutAccountsAreRelayedAndTheirAccountsReachBrowsers()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");

        // A gasho-daemon that does not say it manages accounts is not asked to.
        await browser.send(m(("type", "account.login.start"), ("requestId", "a"), ("machine", machine), ("agent", "claude")));
        var r = await browser.next("command.result");
        Assert.True((string?)o(r["result"])["error"] == "この working server の gasho-daemon は古いため、アカウントを扱えません。gasho-daemon を更新してください。", $"too old: {asJSON(r)}");

        // Its accounts reach browsers, kept to what is expected.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true), ("claudeSubscriptionType", "max"),
            ("accounts", m(("claude", m(("accounts", l(
                m(("id", "home"), ("status", "available"), ("email", "a@example.com"), ("plan", "max"), ("default", true), ("token", "secret")),
                m(("id", "u2"), ("status", "available"), ("email", "b@example.com"), ("default", false))))))))));
        var machineOf = o((await browser.next("machine"))["machine"]);
        string got = asJSON(machineOf["accounts"]);
        Assert.True(got == """{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","plan":"max","status":"available"},{"default":false,"email":"b@example.com","id":"u2","status":"available"}]}}""" &&
            Equals(machineOf["canManageAccounts"], true) && (string?)machineOf["claudeSubscriptionType"] == "max", $"machine: {asJSON(machineOf)}");

        // Checked, relayed, recorded and answered: the answer kept to what is expected.
        await browser.send(m(("type", "account.logout"), ("requestId", "b"), ("machine", machine), ("agent", "claude")));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "b" && (string?)o(r["result"])["error"] == "アカウントの指定が正しくありません。", $"wrong: {asJSON(r)}");
        await browser.send(m(("type", "account.login.start"), ("requestId", "c"), ("machine", machine), ("agent", "claude")));
        var e = o((await browser.next("event"))["event"]);
        Assert.True((string?)e["event"] == "Gasho:account.login.start" && ((string)e["summary"]!).StartsWith("[claude] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var start = await daemon.next("account.login.start");
        Assert.True((string?)start["agent"] == "claude" && (string?)start["requestId"] != "c", $"relayed: {asJSON(start)}");
        var login = m(("loginId", "l1"), ("url", "https://claude.ai/oauth/authorize?x=1"), ("needsCode", true), ("startedAt", 5), ("codeVerifier", "secret"));
        await daemon.send(m(("type", "command.result"), ("requestId", start["requestId"]), ("result", m(("ok", true), ("login", login), ("token", "secret")))));
        r = await browser.next("command.result");
        got = asJSON(r["result"]);
        Assert.True((string?)r["requestId"] == "c" && got == """{"login":{"loginId":"l1","needsCode":true,"startedAt":5,"url":"https://claude.ai/oauth/authorize?x=1"},"ok":true}""", $"result: {asJSON(r)} {got}");

        // The code is relayed, but not written in the operations log.
        await browser.send(m(("type", "account.login.code"), ("requestId", "d"), ("machine", machine), ("loginId", "l1"), ("code", "abc#def")));
        e = o((await browser.next("event"))["event"]);
        string summary = (string)e["summary"]!;
        Assert.True(!summary.Contains("abc", StringComparison.Ordinal) && summary.StartsWith("[login: l1] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var code = await daemon.next("account.login.code");
        Assert.True((string?)code["code"] == "abc#def" && (string?)code["loginId"] == "l1", $"relayed: {asJSON(code)}");

        // The operations log names the account by its e-mail address.
        await browser.send(m(("type", "account.default.set"), ("requestId", "e"), ("machine", machine), ("agent", "claude"), ("account", "u2")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[claude] b@example.com (u2) (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var set = await daemon.next("account.default.set");
        await daemon.send(m(("type", "command.result"), ("requestId", set["requestId"]), ("result", m(("ok", true), ("stoppedTurns", 0)))));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "e" && Equals(o(r["result"])["stoppedTurns"], 0.0), $"result: {asJSON(r)}");
    }

    // An API connection reaches browsers with its name and model only, cannot be made the default account, and is named
    // by its name in the operations log; a session is launched with it as with any account (4rtofl/Gasho.Epic#715).
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestAnAPIConnectionReachesBrowsersByItsNameAndIsNeverTheDefault()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true), ("canPickAccount", true),
            ("accounts", m(("claude", m(("accounts", l(
                m(("id", "home"), ("status", "available"), ("email", "a@example.com"), ("default", true)),
                m(("id", "local"), ("status", "available"), ("default", false),
                    ("api", m(("name", "手元のモデル"), ("model", "qwen3-coder"), ("url", "https://api.example.com"), ("apiKey", "sk-fake"))))))))))));
        var machineOf = o((await browser.next("machine"))["machine"]);
        string got = asJSON(machineOf["accounts"]);
        Assert.True(got == """{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","status":"available"},{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"local","status":"available"}]}}""", $"accounts: {got}");

        await browser.send(m(("type", "account.default.set"), ("requestId", "a"), ("machine", machine), ("agent", "claude"), ("account", "local")));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "a" && (string?)o(r["result"])["error"] == "API 接続は、既定のアカウントにできません。", $"default: {asJSON(r)}");

        await browser.send(m(("type", "session.launch"), ("requestId", "b"), ("machine", machine), ("cwd", "/home/rg"), ("account", "local")));
        var e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).Contains("[account: 手元のモデル (local)]", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var launch = await daemon.next("session.launch");
        Assert.True((string?)launch["account"] == "local", $"launch: {asJSON(launch)}");
        await browser.send(m(("type", "account.logout"), ("requestId", "c"), ("machine", machine), ("agent", "claude"), ("account", "local")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[claude] 手元のモデル (local) (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        await daemon.next("account.logout");

        // The default account is set as before.
        await browser.send(m(("type", "account.default.set"), ("requestId", "d"), ("machine", machine), ("agent", "claude"), ("account", "home")));
        var set = await daemon.next("account.default.set");
        Assert.True((string?)set["account"] == "home", $"set: {asJSON(set)}");
    }

    // The code a browser sends to finish a login is relayed to the working server only: it is written neither in
    // gasho-hub's log nor in the operations log, also when hub.db cannot be written and that is logged
    // (4rtofl/Gasho.Epic#497).
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestTheCodeOfALoginReachesNeitherTheLogNorTheOperationsLog()
    {
        var log = new StringWriter();
        var restore = hublog.WriteTo(log);
        try
        {
            await using var h = await hubT.start();
            var (machine, daemon, browser, _) = await h.registered("1.24.0");
            await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true)));
            await browser.next("machine");

            const string code = "Zq7-login-code#K3";
            async Task login(string requestID)
            {
                await browser.send(m(("type", "account.login.code"), ("requestId", requestID), ("machine", machine), ("loginId", "l1"), ("code", code)));
                var relayed = await daemon.next("account.login.code");
                Assert.True((string?)relayed["code"] == code, $"relayed: {asJSON(relayed)}");
                await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", false), ("error", "コードが違います。")))));
                var r = await browser.next("command.result");
                Assert.True((string?)r["requestId"] == requestID, $"result: {asJSON(r)}");
            }
            await login("a");
            h.failWrites(true);
            await login("b");
            h.failWrites(false);
            await login("c");

            var events = store.RecentEvents(h.App.DB, 100);
            string kept = asJSON(events);
            Assert.True(kept.Contains("Gasho:account.login.code", StringComparison.Ordinal) && !kept.Contains(code, StringComparison.Ordinal), $"operations log: {kept}");
            restore.Dispose();
            string logged = log.ToString();
            Assert.True(logged.Contains("hub.db: cannot write events", StringComparison.Ordinal) && !logged.Contains(code, StringComparison.Ordinal), $"log: {logged}");
        }
        finally
        {
            restore.Dispose();
        }
    }

    // A session asked to run with an account reaches only a gasho-daemon that can choose one for its agent; one that
    // cannot is not sent it, since it would start the session with the default account (4rtofl/Gasho.Epic#498).
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestASessionWithAnAccountIsLaunchedOnlyOnAGashoDaemonThatCanPickIt()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.True((string?)r["requestId"] == requestID, $"command.result: {asJSON(r)}");
            return o(r["result"]);
        }
        var agents = m(
            ("claude", m(("status", "available"), ("canLaunch", true))),
            ("codex", m(("status", "available"), ("canLaunch", true))),
            ("antigravity", m(("status", "available"), ("canLaunch", true))));
        var accounts = m(("claude", m(("accounts", l(
            m(("id", "home"), ("status", "available"), ("email", "a@example.com"), ("default", true)),
            m(("id", "u2"), ("status", "available"), ("email", "b@example.com"), ("default", false)))))));
        async Task<Dictionary<string, object?>> capabilities(params (string Key, object? Value)[] more)
        {
            var c = m(("type", "capabilities"), ("canLaunch", true), ("canResume", true), ("canManageAccounts", true), ("agents", agents), ("accounts", accounts));
            foreach (var (k, v) in more)
            {
                c[k] = v;
            }
            await daemon.send(c);
            return o((await browser.next("machine"))["machine"]);
        }
        const string claudeRefused = "この working server では、Claude Code のセッションのアカウントを選べません。gasho-daemon を更新してください。";
        const string codexRefused = "この working server では、Codex のセッションのアカウントを選べません。gasho-daemon を更新してください。";

        // Without canPickAccount, a launch, fork or resume with an account is refused; without one, it goes as before.
        await capabilities();
        await daemon.send(m(("type", "sessions"), ("sessions", l(
            m(("sessionId", "s1"), ("cwd", "/home/rg"), ("status", "idle")),
            m(("sessionId", "x1"), ("cwd", "/home/rg"), ("status", "idle"), ("agent", "codex"))))));
        await browser.next("machine");
        foreach (var (id, cmd) in new Dictionary<string, Dictionary<string, object?>>
        {
            ["a"] = m(("type", "session.launch"), ("cwd", "/home/rg"), ("account", "u2")),
            ["b"] = m(("type", "session.fork"), ("sessionId", "s1"), ("account", "u2")),
            ["c"] = m(("type", "session.resume"), ("sessionId", "p1"), ("account", "u2")),
        })
        {
            (cmd["requestId"], cmd["machine"]) = (id, machine);
            await browser.send(cmd);
            var r = await result(id);
            Assert.True((string?)r["error"] == claudeRefused, $"{cmd["type"]}: {asJSON(r)}");
        }
        await browser.send(m(("type", "session.launch"), ("requestId", "d"), ("machine", machine), ("cwd", "/home/rg")));
        var launch = await daemon.next("session.launch");
        Assert.True(launch.GetValueOrDefault("account") is null, $"launch: {asJSON(launch)}");

        // With it, the account reaches gasho-daemon as it was asked, and the operations log names it by its e-mail address.
        await capabilities(("canPickAccount", true));
        await browser.send(m(("type", "session.launch"), ("requestId", "e"), ("machine", machine), ("cwd", "/home/rg"), ("account", "u2")));
        var e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).Contains("[account: b@example.com (u2)]", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        launch = await daemon.next("session.launch");
        Assert.True((string?)launch["account"] == "u2", $"launch: {asJSON(launch)}");
        await browser.send(m(("type", "session.fork"), ("requestId", "f"), ("machine", machine), ("sessionId", "s1"), ("name", "copy"), ("account", "home")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("copy [account: a@example.com (home)] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var fork = await daemon.next("session.fork");
        Assert.True((string?)fork["account"] == "home", $"fork: {asJSON(fork)}");
        await browser.send(m(("type", "session.resume"), ("requestId", "g"), ("machine", machine), ("sessionId", "p1"), ("account", "u3")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("p1 [account: u3] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var resume = await daemon.next("session.resume");
        Assert.True((string?)resume["account"] == "u3", $"resume: {asJSON(resume)}");

        // Codex's sessions need canPickCodexAccount: a launch of Codex, and a fork of a session of Codex.
        foreach (var (id, cmd) in new Dictionary<string, Dictionary<string, object?>>
        {
            ["h"] = m(("type", "session.launch"), ("cwd", "/home/rg"), ("agent", "codex"), ("account", "home")),
            ["i"] = m(("type", "session.fork"), ("sessionId", "x1"), ("account", "home")),
        })
        {
            (cmd["requestId"], cmd["machine"]) = (id, machine);
            await browser.send(cmd);
            var r = await result(id);
            Assert.True((string?)r["error"] == codexRefused, $"{cmd["type"]}: {asJSON(r)}");
        }
        var machineOf = await capabilities(("canPickAccount", true), ("canPickCodexAccount", true));
        Assert.True(Equals(machineOf["canPickAccount"], true) && Equals(machineOf["canPickCodexAccount"], true), $"machine: {asJSON(machineOf)}");
        await browser.send(m(("type", "session.fork"), ("requestId", "j"), ("machine", machine), ("sessionId", "x1"), ("account", "home")));
        fork = await daemon.next("session.fork");
        Assert.True((string?)fork["account"] == "home", $"fork: {asJSON(fork)}");

        // Antigravity's sessions need canPickAntigravityAccount (4rtofl/Gasho.Epic#777): a launch, and a fork of a
        // session of Antigravity.
        await daemon.send(m(("type", "sessions"), ("sessions", l(
            m(("sessionId", "s1"), ("cwd", "/home/rg"), ("status", "idle")),
            m(("sessionId", "x1"), ("cwd", "/home/rg"), ("status", "idle"), ("agent", "codex")),
            m(("sessionId", "g1"), ("cwd", "/home/rg"), ("status", "idle"), ("agent", "antigravity"))))));
        await browser.next("machine");
        foreach (var (id, cmd) in new Dictionary<string, Dictionary<string, object?>>
        {
            ["k1"] = m(("type", "session.launch"), ("cwd", "/home/rg"), ("agent", "antigravity"), ("account", "home")),
            ["k2"] = m(("type", "session.fork"), ("sessionId", "g1"), ("account", "home")),
        })
        {
            (cmd["requestId"], cmd["machine"]) = (id, machine);
            await browser.send(cmd);
            var r = await result(id);
            Assert.True((string?)r["error"] == "この working server では、Antigravity のセッションのアカウントを選べません。gasho-daemon を更新してください。", $"antigravity {cmd["type"]}: {asJSON(r)}");
        }
        machineOf = await capabilities(("canPickAccount", true), ("canPickCodexAccount", true), ("canPickAntigravityAccount", true));
        Assert.True(Equals(machineOf["canPickAntigravityAccount"], true), $"machine: {asJSON(machineOf)}");
        await browser.send(m(("type", "session.launch"), ("requestId", "k3"), ("machine", machine), ("cwd", "/home/rg"), ("agent", "antigravity"), ("account", "g2")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).Contains("[antigravity] [account: g2]", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        launch = await daemon.next("session.launch");
        Assert.True((string?)launch["account"] == "g2" && (string?)launch["agent"] == "antigravity", $"launch: {asJSON(launch)}");
        await browser.send(m(("type", "session.fork"), ("requestId", "k4"), ("machine", machine), ("sessionId", "g1"), ("account", "g2")));
        await browser.next("event");
        fork = await daemon.next("session.fork");
        Assert.True((string?)fork["account"] == "g2", $"fork: {asJSON(fork)}");

        // A logout goes with force, and the sessions that keep one without it reach the browser.
        await browser.send(m(("type", "account.logout"), ("requestId", "l"), ("machine", machine), ("agent", "claude"), ("account", "u2"), ("force", true)));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[claude] b@example.com (u2) [force] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var logout = await daemon.next("account.logout");
        Assert.True(Equals(logout["force"], true), $"logout: {asJSON(logout)}");
        await browser.send(m(("type", "account.logout"), ("requestId", "m"), ("machine", machine), ("agent", "claude"), ("account", "u2")));
        logout = await daemon.next("account.logout");
        await daemon.send(m(("type", "command.result"), ("requestId", logout["requestId"]), ("result", m(("ok", false), ("error", "使っています。"), ("inUse", l("s1"))))));
        var inUse = await result("m");
        Assert.True(inUse.GetValueOrDefault("inUse") is List<object?> { Count: > 0 } ids && (string?)ids[0] == "s1", $"in use: {asJSON(inUse)}");
    }

    // The usage of each account is read when asked for and kept apart, by working server, agent and account; the usage
    // of the default account of Claude Code goes as before (4rtofl/Gasho.Epic#500).
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestTheUsageOfEachAccountIsReadAndKeptApart()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("1.24.0");
        static async Task<(Dictionary<string, object?> M, Dictionary<string, object?> U)> usage(peer p)
        {
            var got = await p.next("machine.usage");
            return (got, o(got["usage"]));
        }
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canReadUsage", true)));
        await browser.next("machine");

        // A gasho-daemon that cannot read an account's usage is not asked to: the browser is told why.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0), ("agent", "claude"), ("account", "u2")));
        var (mu, u) = await usage(browser);
        Assert.True((string?)mu["agent"] == "claude" && (string?)mu["account"] == "u2" &&
            (string?)u["error"] == "この working server では、アカウントごとの使用量を読めません。gasho-daemon を更新してください。", $"too old: {asJSON(mu)}");

        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canReadUsage", true), ("canReadAccountUsage", true)));
        var machineOf = o((await browser.next("machine"))["machine"]);
        Assert.True(Equals(machineOf["canReadAccountUsage"], true), $"machine: {asJSON(machineOf)}");
        // A browser that never asked for an account's usage is told only the default account's.
        var older = await h.dial("/ws/client", cookie);
        await older.next("snapshot");

        // Claude Code's account: asked for with the agent and the account, answered with the account the limits were
        // read with.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0), ("agent", "claude"), ("account", "u2")));
        (mu, u) = await usage(browser);
        Assert.True((string?)mu["account"] == "u2" && Equals(u.GetValueOrDefault("reading"), true), $"reading: {asJSON(mu)}");
        var get = await daemon.next("usage.get");
        Assert.True((string?)get["agent"] == "claude" && (string?)get["account"] == "u2", $"usage.get: {asJSON(get)}");
        var limits = m(("at", 5), ("available", true), ("fiveHour", m(("percent", 30))), ("models", l()), ("account", "u2"));
        await daemon.send(m(("type", "usage"), ("agent", "claude"), ("account", "u2"), ("usage", limits)));
        (mu, u) = await usage(browser);
        Assert.True((string?)mu["account"] == "u2" && u.GetValueOrDefault("reading") is null && (string?)o(u["usage"])["account"] == "u2", $"usage: {asJSON(mu)}");

        // Codex's default account: its limits are in codex.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0), ("agent", "codex")));
        await usage(browser);
        get = await daemon.next("usage.get");
        Assert.True((string?)get["agent"] == "codex" && get.GetValueOrDefault("account") is null, $"usage.get: {asJSON(get)}");
        await daemon.send(m(("type", "usage"), ("agent", "codex"), ("codex", m(("at", 6), ("primary", m(("percent", 40), ("minutes", 300)))))));
        (mu, u) = await usage(browser);
        Assert.True((string?)mu["agent"] == "codex" && mu.GetValueOrDefault("account") is null && Equals(o(o(u["codex"])["primary"])["percent"], 40.0), $"codex: {asJSON(mu)}");

        // Without agent and account, as before: to every browser, in the old shape.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0)));
        await usage(browser);
        get = await daemon.next("usage.get");
        Assert.True(get.Count == 1, $"usage.get: {asJSON(get)}");
        await daemon.send(m(("type", "usage"), ("usage", m(("at", 7), ("available", true), ("models", l())))));
        (mu, u) = await usage(older);
        Assert.True(mu.GetValueOrDefault("agent") is null && Equals(u.GetValueOrDefault("reading"), true), $"older: {asJSON(mu)}");
        foreach (var p in new[] { browser, older })
        {
            (mu, u) = await usage(p);
            Assert.True(mu.GetValueOrDefault("agent") is null && u.GetValueOrDefault("reading") is null && Equals(o(u["usage"])["at"], 7.0), $"default: {asJSON(mu)}");
        }

        // What is known and young enough is told to the browser that asks, without reading it again; the default
        // account of Claude Code stays apart from u2.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 60_000), ("agent", "claude"), ("account", "u2")));
        (mu, u) = await usage(browser);
        Assert.True((string?)mu["account"] == "u2" && Equals(o(u["usage"])["at"], 5.0), $"known: {asJSON(mu)}");
        var later = await h.dial("/ws/client", cookie);
        var snapshot = await later.next("snapshot");
        string got = asJSON(snapshot["usage"]);
        Assert.True(got == """{"MACHINE":{"usage":{"at":7,"available":true,"models":[]}}}""".Replace("MACHINE", machine, StringComparison.Ordinal), $"snapshot: {got}");

        // An agent without accounts to read is not asked for.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0), ("agent", "antigravity")));
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0), ("agent", "codex"), ("account", "x1")));
        get = await daemon.next("usage.get");
        Assert.True((string?)get["account"] == "x1", $"usage.get: {asJSON(get)}");
    }
}
