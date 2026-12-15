// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/accounts_api_test.go: an API connection added, and Antigravity's accounts, through the relay. They
// wait for the commands relayed and the capabilities of a gasho-daemon (4rtofl/Gasho.Hub#208).

namespace Gasho.Hub.Tests.Relay;

using System.Text;
using Gasho.Hub.HubLog;

static class accountsApiTest
{
    /// <summary>Every message sent to the peer that it has not taken yet, up to the pong of a ping sent now, as they
    /// were sent.</summary>
    internal static async Task<List<string>> sentUntilPong(this peer p)
    {
        await p.send(peer.m(("type", "ping")));
        var sent = new List<string>();
        while (true)
        {
            var got = await p.next("");
            sent.Add(peer.asJSON(got));
            if ((string?)got.GetValueOrDefault("type") == "pong")
            {
                return sent;
            }
        }
    }

    /// <summary>What the files of hub.db hold (the database, its journal and its write-ahead log), as they are
    /// now.</summary>
    internal static byte[] filesOf(this hubT h)
    {
        var all = new MemoryStream();
        string dir = Path.GetDirectoryName(h.DBFile)!;
        var matches = Directory.GetFiles(dir, Path.GetFileName(h.DBFile) + "*");
        Array.Sort(matches, StringComparer.Ordinal);
        foreach (string f in matches)
        {
            all.Write(File.ReadAllBytes(f));
        }
        Assert.True(all.Length > 0, $"no hub.db at {h.DBFile}");
        return all.ToArray();
    }

    internal static bool holds(byte[] all, string s) => all.AsSpan().IndexOf(Encoding.UTF8.GetBytes(s)) >= 0;
}

[Collection(hubLog.Collection)]
public sealed class AccountsApiTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    // An API connection added from a screen (account.api.add, 4rtofl/Gasho.Epic#777) reaches the gasho-daemon that
    // says it can add one, with its key; the key is kept nowhere by the Gasho server: neither in its log, nor in hub.db,
    // nor in what reaches any browser (the operations log, the machine, the answer), also when hub.db cannot be written
    // and when gasho-daemon tells the key back.
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestTheKeyOfAnAPIConnectionAddedReachesTheWorkingServerOnly()
    {
        var log = new StringWriter();
        var restore = hublog.WriteTo(log);
        try
        {
            await using var h = await hubT.start();
            var (machine, daemon, browser, cookie) = await h.registered("1.24.0");
            var other = await h.dial("/ws/client", cookie);
            await other.next("snapshot");

            const string key = "sk-fake-Zq7K3-api-key";
            Dictionary<string, object?> add(string requestID, params (string Key, object? Value)[] more)
            {
                var cmd = m(("type", "account.api.add"), ("requestId", requestID), ("machine", machine),
                    ("name", "手元のモデル"), ("url", "http://192.168.1.10:8080/v1"), ("model", "qwen3-coder"), ("key", key));
                foreach (var (k, v) in more)
                {
                    cmd[k] = v;
                }
                return cmd;
            }
            async Task<Dictionary<string, object?>> result(string requestID)
            {
                var r = await browser.next("command.result");
                Assert.True((string?)r["requestId"] == requestID, $"command.result: {asJSON(r)}");
                string b = asJSON(r);
                Assert.False(b.Contains(key, StringComparison.Ordinal), $"the key is told back: {b}");
                return o(r["result"]);
            }

            // A gasho-daemon that does not say it can add one is not sent it.
            await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true)));
            await browser.next("machine");
            await browser.send(add("a"));
            var r = await result("a");
            Assert.True((string?)r["error"] == "この working server の gasho-daemon は古いため、API 接続を登録できません。gasho-daemon を更新してください。", $"too old: {asJSON(r)}");
            // One that is not as gasho-daemon account add-api takes is refused, without its key in the error.
            await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true), ("canAddApiAccount", true)));
            var machineOf = o((await browser.next("machine"))["machine"]);
            Assert.True(Equals(machineOf["canAddApiAccount"], true), $"machine: {asJSON(machineOf)}");
            await browser.send(add("b", ("url", "http://api.example.com/v1")));
            r = await result("b");
            Assert.True((string?)r["error"] == "http の URL は、このマシン・プライベートアドレス・Tailscale のアドレスだけに使えます。ほかは https にしてください。", $"url: {asJSON(r)}");
            await browser.send(add("c", ("key", key + " " + key)));
            r = await result("c");
            Assert.True((string?)r["error"] == "API キーは、空白と制御文字を含まない 1〜4096 バイトの 1 行にしてください。", $"key: {asJSON(r)}");

            // Relayed with what the protocol names; written in the operations log by its name and model, without its
            // URL or key.
            await browser.send(add("d", ("contextTokens", 32768), ("apiKey", "sk-other")));
            var e = o((await browser.next("event"))["event"]);
            Assert.True((string?)e["event"] == "Gasho:account.api.add" && ((string)e["summary"]!).StartsWith("[api] 手元のモデル (qwen3-coder) (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
            var relayed = await daemon.next("account.api.add");
            Assert.True((string?)relayed["key"] == key && (string?)relayed["name"] == "手元のモデル" && (string?)relayed["url"] == "http://192.168.1.10:8080/v1" &&
                (string?)relayed["model"] == "qwen3-coder" && Equals(relayed["contextTokens"], 32768.0) && relayed.GetValueOrDefault("apiKey") is null &&
                (string?)relayed["requestId"] != "d", $"relayed: {asJSON(relayed)}");
            // An answer that tells the key back reaches the browser without it.
            await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]),
                ("result", m(("ok", false), ("error", "キー " + key + " で接続できません。")))));
            r = await result("d");
            Assert.True((string?)r["error"] == "キー … で接続できません。", $"told back: {asJSON(r)}");

            // While hub.db cannot be written (and that is logged), and once it can again.
            h.failWrites(true);
            await browser.send(add("e"));
            relayed = await daemon.next("account.api.add");
            await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", false), ("error", "だめ")))));
            await result("e");
            h.failWrites(false);
            await browser.send(add("f"));
            relayed = await daemon.next("account.api.add");
            await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", true), ("account", "api-1"), ("key", key)))));
            r = await result("f");
            Assert.True(Equals(r["ok"], true) && (string?)r["account"] == "api-1", $"added: {asJSON(r)}");
            // The API connection added reaches the browsers with its name and model, whatever gasho-daemon sends.
            await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true), ("canAddApiAccount", true),
                ("accounts", m(("claude", m(("accounts", l(
                    m(("id", "home"), ("status", "available"), ("email", "a@example.com"), ("default", true)),
                    m(("id", "api-1"), ("status", "available"), ("default", false),
                        ("api", m(("name", "手元のモデル"), ("model", "qwen3-coder"), ("url", "http://192.168.1.10:8080/v1"), ("key", key))))))))))));
            string got = asJSON(o((await browser.next("machine"))["machine"])["accounts"]);
            Assert.True(got == """{"claude":{"accounts":[{"default":true,"email":"a@example.com","id":"home","status":"available"},{"api":{"model":"qwen3-coder","name":"手元のモデル"},"default":false,"id":"api-1","status":"available"}]}}""", $"accounts: {got}");

            // Nowhere: what the other browser was sent, what the browser that added it was sent besides, hub.db, the
            // log.
            string sent = string.Join("\n", [.. await other.sentUntilPong(), .. await browser.sentUntilPong()]);
            Assert.True(sent.Contains("Gasho:account.api.add", StringComparison.Ordinal) && sent.Contains("手元のモデル", StringComparison.Ordinal) &&
                !sent.Contains(key, StringComparison.Ordinal) && !sent.Contains("192.168.1.10", StringComparison.Ordinal), $"sent: {sent}");
            h.Hub.Stop();
            var db = h.filesOf();
            Assert.True(accountsApiTest.holds(db, "Gasho:account.api.add") && !accountsApiTest.holds(db, key) && !accountsApiTest.holds(db, "192.168.1.10"),
                "hub.db holds the key or the URL");
            restore.Dispose();
            string logged = log.ToString();
            Assert.True(logged.Contains("hub.db: cannot write events", StringComparison.Ordinal) && !logged.Contains(key, StringComparison.Ordinal), $"log: {logged}");
        }
        finally
        {
            restore.Dispose();
        }
    }

    // Antigravity's accounts (4rtofl/Gasho.Epic#777) are handled only by a gasho-daemon that says
    // canManageAntigravityAccounts: its accounts reach the browsers, and its commands go to it as Claude's and Codex's do.
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#208")]
    public async Task TestAntigravitysAccountsReachOnlyAGashoDaemonThatHandlesThem()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.True((string?)r["requestId"] == requestID, $"command.result: {asJSON(r)}");
            return o(r["result"]);
        }
        var commands = new[]
        {
            m(("type", "account.login.start"), ("agent", "antigravity")),
            m(("type", "account.logout"), ("agent", "antigravity"), ("account", "g2")),
            m(("type", "account.default.set"), ("agent", "antigravity"), ("account", "g2")),
        };

        // A gasho-daemon that handles Claude's and Codex's accounts only is not sent Antigravity's; Claude's still go.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true)));
        await browser.next("machine");
        for (int i = 0; i < commands.Length; i++)
        {
            var cmd = commands[i];
            string id = ((char)('a' + i)).ToString();
            (cmd["requestId"], cmd["machine"]) = (id, machine);
            await browser.send(cmd);
            var r = await result(id);
            Assert.True((string?)r["error"] == "この working server の gasho-daemon は古いため、Antigravity のアカウントを扱えません。gasho-daemon を更新してください。", $"{cmd["type"]}: {asJSON(r)}");
        }
        await browser.send(m(("type", "account.login.start"), ("requestId", "x"), ("machine", machine), ("agent", "claude")));
        var start = await daemon.next("account.login.start");
        Assert.True((string?)start["agent"] == "claude", $"claude: {asJSON(start)}");

        // One that handles them: its accounts and its login reach the browsers, and its commands go to it.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canManageAccounts", true), ("canManageAntigravityAccounts", true),
            ("accounts", m(("antigravity", m(("accounts", l(
                m(("id", "home"), ("status", "available"), ("email", "g@example.com"), ("default", true), ("token", "secret")),
                m(("id", "g2"), ("status", "available"), ("email", "h@example.com"), ("default", false))))))))));
        var machineOf = o((await browser.next("machine"))["machine"]);
        string got = asJSON(machineOf["accounts"]);
        Assert.True(Equals(machineOf["canManageAntigravityAccounts"], true) &&
            got == """{"antigravity":{"accounts":[{"default":true,"email":"g@example.com","id":"home","status":"available"},{"default":false,"email":"h@example.com","id":"g2","status":"available"}]}}""",
            $"machine: {asJSON(machineOf)} {got}");
        await browser.send(m(("type", "account.login.start"), ("requestId", "s"), ("machine", machine), ("agent", "antigravity")));
        var e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[antigravity] (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        start = await daemon.next("account.login.start");
        var login = m(("loginId", "l1"), ("url", "https://accounts.google.com/o/oauth2/auth?x=1"), ("needsCode", true), ("startedAt", 5));
        await daemon.send(m(("type", "command.result"), ("requestId", start["requestId"]), ("result", m(("ok", true), ("login", login)))));
        var answered = await result("s");
        Assert.True(Equals(o(answered["login"])["needsCode"], true), $"login: {asJSON(answered)}");
        await browser.send(m(("type", "account.default.set"), ("requestId", "t"), ("machine", machine), ("agent", "antigravity"), ("account", "g2")));
        e = o((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("[antigravity] h@example.com (g2) (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var set = await daemon.next("account.default.set");
        Assert.True((string?)set["agent"] == "antigravity" && (string?)set["account"] == "g2", $"set: {asJSON(set)}");
        await browser.send(m(("type", "account.logout"), ("requestId", "u"), ("machine", machine), ("agent", "antigravity"), ("account", "g2")));
        var logout = await daemon.next("account.logout");
        Assert.True((string?)logout["agent"] == "antigravity" && (string?)logout["account"] == "g2", $"logout: {asJSON(logout)}");
    }
}
