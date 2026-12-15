// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/senju_test.go: the Senjus (the Beta feature senju, docs/senju.md). A Senju is registered with
// /api/pair, as in Go's tests.

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using System.Text;
using Gasho.Hub.Json;
using Gasho.Hub.Relay;

public sealed class SenjuTests
{
    static readonly HttpClient client = new(new SocketsHttpHandler { UseCookies = false, AllowAutoRedirect = false });

    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    /// <summary>Registers a Senju: its device id and token.</summary>
    static async Task<(string ID, string Token)> pairSenju(hubT h, string name)
    {
        using var body = new StringContent(asJSON(m(("code", h.code()), ("kind", "senju"), ("name", name))), Encoding.UTF8, "application/json");
        using var res = await client.PostAsync(h.URL + "/api/pair", body, TestContext.Current.CancellationToken);
        string text = await res.Content.ReadAsStringAsync(TestContext.Current.CancellationToken);
        var got = json.Unmarshal(text) as Dictionary<string, object?>;
        Assert.True((int)res.StatusCode == 201 && got?["token"] is string && got["deviceId"] is string && (string?)got["name"] == name, $"pair a Senju: {(int)res.StatusCode} {text}");
        return ((string)got!["deviceId"]!, (string)got["token"]!);
    }

    /// <summary>Connects a gasho-senju and says hello; welcome is not waited for.</summary>
    static async Task<peer> senjuSays(hubT h, string id, string token)
    {
        var p = await h.dial("/ws/senju");
        await p.send(m(("type", "hello"), ("deviceId", id), ("token", token), ("senjuVersion", "0.1.0"), ("platform", "x11")));
        return p;
    }

    /// <summary>Connects a gasho-senju, said hello and welcomed, which tells its state: one screen, not stopped.
    /// </summary>
    static async Task<peer> connectSenju(hubT h, string id, string token)
    {
        var p = await senjuSays(h, id, token);
        await p.next("welcome");
        await p.send(senjuStatus(false));
        return p;
    }

    static Dictionary<string, object?> senjuStatus(bool stopped) => m(("type", "status"), ("stopped", stopped),
        ("screens", l(m(("id", "0"), ("name", "Xvfb"), ("primary", true), ("width", 1440), ("height", 900), ("junk", 1)))));

    /// <summary>A working server whose gasho-daemon knows the Beta feature senju and was told the Senjus, and a
    /// browser.</summary>
    static async Task<(string Machine, peer Daemon, peer Browser, string Cookie)> senjuDaemon(hubT h)
    {
        var (machine, daemon, browser, cookie) = await h.registered("1.91.0");
        await daemonKnowsSenju(daemon);
        await browser.next("machine");
        return (machine, daemon, browser, cookie);
    }

    /// <summary>The gasho-daemon says it knows the Beta feature senju, and is told it is enabled, and the Senjus.
    /// </summary>
    static async Task daemonKnowsSenju(peer daemon)
    {
        await daemon.send(m(("type", "capabilities"), ("betaFeatures", l("senju"))));
        var b = await daemon.next("beta");
        Assert.True(((List<object?>)b["enabled"]!).Contains("senju"), $"beta: {asJSON(b)}");
        await daemon.next("senju");
    }

    /// <summary>The Senju id of a senju message.</summary>
    static Dictionary<string, object?> senjuOf(Dictionary<string, object?> msg, string id)
    {
        foreach (var d in (List<object?>)msg["devices"]!)
        {
            if ((string?)o(d)["id"] == id)
            {
                return o(d);
            }
        }
        Assert.Fail($"no Senju {id}: {asJSON(msg)}");
        return null!;
    }

    /// <summary>A gasho-daemon's screen.request of a command.</summary>
    static Dictionary<string, object?> screenRequest(string rid, string session, string device, Dictionary<string, object?> command, string permissionID = "")
    {
        var r = m(("type", "screen.request"), ("requestId", rid), ("sessionId", session), ("device", device), ("command", command));
        if (permissionID != "")
        {
            r["permissionId"] = permissionID;
        }
        return r;
    }

    static Dictionary<string, object?> screenshot => m(("type", "screenshot"));

    static Dictionary<string, object?> click => m(("type", "click"), ("x", 10), ("y", 20));

    /// <summary>The kind of refusal of a gasho-daemon's next screen.result, of request rid ("" when it was not
    /// refused).</summary>
    static async Task<string> refusedOf(peer daemon, string rid)
    {
        var r = await daemon.next("screen.result");
        Assert.True((string?)r["requestId"] == rid, $"screen.result: {asJSON(r)}");
        if (o(r["result"]).GetValueOrDefault("refused") is not Dictionary<string, object?> refused)
        {
            return "";
        }
        Assert.True((string?)refused["reason"] != "", $"no reason: {asJSON(r)}");
        return (string)refused["kind"]!;
    }

    /// <summary>The command of request rid reaches the Senju, which answers it, and the answer reaches the
    /// gasho-daemon.</summary>
    static async Task<Dictionary<string, object?>> passes(peer daemon, peer senju, string rid)
    {
        var got = await senju.next("screen.request");
        Assert.True((string?)got["requestId"] != rid, $"the gasho-daemon's request id was passed on: {asJSON(got)}");
        await senju.send(m(("type", "screen.result"), ("requestId", got["requestId"]), ("result", m(("text", "ok")))));
        string kind = await refusedOf(daemon, rid);
        Assert.True(kind == "", $"refused: {kind}");
        return got;
    }

    static object? field(object? v, string key) => (v as Dictionary<string, object?>)?.GetValueOrDefault(key);

    // A Senju registers as a working server does, with its token; the devices list it with its kind.
    [Fact]
    public async Task TestASenjuIsPairedWithItsTokenAndListedAmongTheDevices()
    {
        await using var h = await hubT.start();
        var (_, _, _, cookie) = await h.registered("1.91.0");
        var (id, _) = await pairSenju(h, "デスクトップ");
        using var req = new HttpRequestMessage(HttpMethod.Get, h.URL + "/api/devices");
        req.Headers.Add("Cookie", cookie);
        using var res = await client.SendAsync(req, TestContext.Current.CancellationToken);
        string data = await res.Content.ReadAsStringAsync(TestContext.Current.CancellationToken);
        bool found = false;
        foreach (var d in json.Unmarshal(data) as List<object?> ?? [])
        {
            if ((string?)o(d)["id"] == id)
            {
                found = (string?)o(d)["kind"] == "senju" && (string?)o(d)["name"] == "デスクトップ";
            }
        }
        Assert.True(found, $"devices: {data}");
    }

    // A gasho-daemon's command goes to the Senju once its policy lets it, with the fields gasho-senju knows, and its
    // answer comes back with those gasho-daemon knows. One that cannot go is refused by the Gasho server.
    [Fact]
    public async Task TestAScreenCommandIsRelayedAndRefusedWhenItCannotGo()
    {
        var ct = TestContext.Current.CancellationToken;
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await senjuDaemon(h);
        var watched = m(("sessionId", "s1"), ("cwd", "/home/rg"), ("name", "画面の確かめ"), ("status", "busy"), ("managed", true));
        await daemon.send(m(("type", "sessions"), ("sessions", l(watched))));
        await browser.next("machine");
        var (id, token) = await pairSenju(h, "desktop");

        // Not connected yet: unknown to the relay, then not told its state.
        await daemon.send(screenRequest("r1", "s1", id, screenshot));
        Assert.Equal("offline", await refusedOf(daemon, "r1"));
        var senju = await senjuSays(h, id, token);
        await senju.next("welcome");
        var s = senjuOf(await browser.next("senju"), id);
        Assert.True(Equals(s["connected"], true) && (string?)s["version"] == "0.1.0" && (string?)s["platform"] == "x11" && (string?)s["policy"] == "ask", $"connected: {asJSON(s)}");
        await daemon.next("senju");
        await daemon.send(screenRequest("r2", "s1", id, screenshot));
        Assert.Equal("offline", await refusedOf(daemon, "r2"));
        await senju.send(senjuStatus(false));
        s = senjuOf(await browser.next("senju"), id);
        var want = l(m(("id", "0"), ("name", "Xvfb"), ("primary", true), ("width", 1440.0), ("height", 900.0)));
        Assert.True(asJSON(s["screens"]) == asJSON(want), $"screens: {asJSON(s["screens"])}");
        await daemon.next("senju");

        // Asked for every level (the default): nothing goes without the person's leave.
        await daemon.send(screenRequest("r3", "s1", id, screenshot));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r3"));

        // Viewing is not asked for: the screenshot goes, with the session, the fields gasho-senju knows only.
        await browser.send(m(("type", "senju.policy.set"), ("requestId", "a"), ("device", id), ("policy", "view")));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True((string?)s["policy"] == "view", $"policy: {asJSON(s)}");
        var r = await HeadingsTests.resultOf(browser, "a");
        Assert.True(Equals(r["ok"], true), $"policy.set: {asJSON(r)}");
        s = senjuOf(await daemon.next("senju"), id);
        Assert.True((string?)s["policy"] == "view", $"daemon told: {asJSON(s)}");
        await daemon.send(screenRequest("r4", "s1", id, m(("type", "screenshot"), ("screen", "0"), ("unknown", true))));
        var got = await senju.next("screen.request");
        Assert.True(asJSON(got["session"]) == asJSON(m(("machine", machine), ("sessionId", "s1"), ("name", "画面の確かめ"))) &&
            asJSON(got["command"]) == asJSON(m(("type", "screenshot"), ("screen", "0"))), $"passed on: {asJSON(got)}");
        await senju.send(m(("type", "screen.result"), ("requestId", got["requestId"]), ("result", m(
            ("image", m(("mime", "image/png"), ("data", "iVBORw0="), ("width", 1440), ("height", 900), ("screen", "0"), ("extra", 1))),
            ("text", "撮りました"), ("later", "a field gasho-daemon does not know")))));
        var result = await daemon.next("screen.result");
        var wantResult = m(("image", m(("mime", "image/png"), ("data", "iVBORw0="), ("width", 1440.0), ("height", 900.0), ("screen", "0"))), ("text", "撮りました"));
        Assert.True((string?)result["requestId"] == "r4" && asJSON(result["result"]) == asJSON(wantResult), $"result: {asJSON(result)}");
        // Operating is still asked for; a command it cannot read is refused.
        await daemon.send(screenRequest("r5", "s1", id, click));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r5"));
        await daemon.send(screenRequest("r6", "s1", id, m(("type", "zoom"), ("x", 1))));
        Assert.Equal("unsupported", await refusedOf(daemon, "r6"));

        // Waiting for the person, stopped, set off: refused, each with its kind.
        await senju.send(m(("type", "status"), ("stopped", false), ("needsHuman", "ロック画面を解いてください"), ("screens", l())));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True((string?)s["needsHuman"] == "ロック画面を解いてください", $"needsHuman: {asJSON(s)}");
        await daemon.send(screenRequest("r7", "s1", id, screenshot));
        Assert.Equal("needsHuman", await refusedOf(daemon, "r7"));
        await senju.send(senjuStatus(true));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True(Equals(s["stopped"], true), $"stopped: {asJSON(s)}");
        await daemon.send(screenRequest("r8", "s1", id, screenshot));
        Assert.Equal("stopped", await refusedOf(daemon, "r8"));
        await senju.send(senjuStatus(false));
        await browser.send(m(("type", "senju.policy.set"), ("requestId", "b"), ("device", id), ("policy", "off")));
        await HeadingsTests.resultOf(browser, "b");
        await daemon.send(screenRequest("r9", "s1", id, screenshot));
        Assert.Equal("policy", await refusedOf(daemon, "r9"));
        await browser.send(m(("type", "senju.policy.set"), ("requestId", "c"), ("device", id), ("policy", "everything")));
        r = await HeadingsTests.resultOf(browser, "c");
        Assert.True(Equals(r["ok"], false), $"a wrong policy: {asJSON(r)}");

        // The policy is kept with the device: a browser connecting after a restart is told it.
        await browser.send(m(("type", "senju.policy.set"), ("requestId", "d"), ("device", id), ("policy", "operate")));
        await HeadingsTests.resultOf(browser, "d");
        await daemon.send(screenRequest("r10", "s1", id, click));
        got = await passes(daemon, senju, "r10");
        Assert.True(asJSON(got["command"]) == asJSON(m(("type", "click"), ("x", 10.0), ("y", 20.0))), $"click: {asJSON(got)}");

        // A command under way when the Senju goes is refused; after that, it is offline.
        await daemon.send(screenRequest("r11", "s1", id, screenshot));
        await senju.next("screen.request");
        await senju.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", ct);
        Assert.Equal("offline", await refusedOf(daemon, "r11"));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True(Equals(s["connected"], false) && ((List<object?>)s["screens"]!).Count == 0, $"gone: {asJSON(s)}");
        await daemon.send(screenRequest("r12", "s1", id, screenshot));
        Assert.Equal("offline", await refusedOf(daemon, "r12"));

        await h.restart();
        var page = await h.dial("/ws/client", cookie);
        s = senjuOf(m(("devices", (await page.next("snapshot"))["senju"])), id);
        Assert.True((string?)s["policy"] == "operate" && Equals(s["connected"], false), $"after a restart: {asJSON(s)}");

        // A wrong token, or another device's, is refused.
        var bad = await senjuSays(h, id, "wrong");
        Assert.Equal((int)relay.CloseInvalidCredentials, (await bad.closed()).Code);
    }

    // The Gasho server lets a command go on the person's leave it recorded itself, not on what gasho-daemon says: an
    // answer "allow" lets one command go, "always" and screen.grant the session's, until screen.revoke, the session's
    // end, or the Senju stopping. Only one session may operate a Senju.
    [Fact]
    public async Task TestOnlyWhatThePersonAllowedReachesTheSenju()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await senjuDaemon(h);
        var (id, token) = await pairSenju(h, "desktop");
        var senju = await connectSenju(h, id, token);
        await daemon.next("senju");
        await daemon.next("senju");
        Dictionary<string, object?> ask(string pid, string level, bool holder)
        {
            var screen = m(("device", id), ("deviceName", "desktop"), ("level", level));
            if (holder)
            {
                screen["holder"] = m(("machine", "m"), ("sessionId", "s2"));
            }
            return m(("id", pid), ("toolName", "mcp__gasho__screen"), ("input", "{}"), ("at", 1), ("screen", screen));
        }
        async Task sessions(params object?[] s1Asks)
        {
            await daemon.send(m(("type", "sessions"), ("sessions", l(
                // gasho-daemon says s1 may operate: the Gasho server does not take it as leave.
                m(("sessionId", "s1"), ("cwd", "/home/rg"), ("status", "waiting"), ("managed", true), ("permissionRequests", l(s1Asks)),
                    ("screenGrants", l(m(("device", id), ("deviceName", "desktop"), ("level", "operate"))))),
                m(("sessionId", "s2"), ("cwd", "/home/rg"), ("status", "busy"), ("managed", true))))));
            await browser.next("machine");
        }
        async Task answer(string rid, string session, string pid, string decision)
        {
            await browser.send(m(("type", "permission.answer"), ("requestId", rid), ("machine", machine), ("sessionId", session), ("permissionId", pid), ("decision", decision)));
            var got = await daemon.next("permission.answer");
            Assert.True((string?)got["permissionId"] == pid, $"answer relayed: {asJSON(got)}");
        }
        await sessions(ask("p1", "view", false));
        await daemon.send(screenRequest("r1", "s1", id, screenshot));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r1"));

        // "allow": that question's command, once, of that session only.
        await answer("a", "s1", "p1", "allow");
        await daemon.send(screenRequest("r2", "s2", id, screenshot, "p1"));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r2"));
        await daemon.send(screenRequest("r3", "s1", id, screenshot, "p1"));
        await passes(daemon, senju, "r3");
        await daemon.send(screenRequest("r4", "s1", id, screenshot, "p1"));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r4"));

        // "always" to operate: s1 operates for the rest of the session, and is the operator.
        await sessions(ask("p2", "operate", false));
        await browser.send(m(("type", "permission.answer"), ("requestId", "b"), ("machine", machine), ("sessionId", "s1"), ("permissionId", "p2"), ("decision", "always")));
        var s = senjuOf(await browser.next("senju"), id);
        Assert.True(asJSON(s.GetValueOrDefault("operator")) == asJSON(m(("machine", machine), ("sessionId", "s1"))), $"operator: {asJSON(s)}");
        // The gasho-daemon is told the new operator before the answer.
        s = senjuOf(await daemon.next("senju"), id);
        Assert.True((string?)field(s.GetValueOrDefault("operator"), "sessionId") == "s1", $"daemon told: {asJSON(s)}");
        await daemon.next("permission.answer");
        foreach (string rid in (string[])["r5", "r6"])
        {
            await daemon.send(screenRequest(rid, "s1", id, click));
            await passes(daemon, senju, rid);
        }

        // screen.grant moves operating to s2; s1 keeps viewing.
        await browser.send(m(("type", "screen.grant"), ("requestId", "c"), ("machine", machine), ("sessionId", "s2"), ("device", id), ("level", "operate")));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True((string?)field(s.GetValueOrDefault("operator"), "sessionId") == "s2", $"moved: {asJSON(s)}");
        await daemon.next("screen.grant");
        await daemon.send(screenRequest("r7", "s1", id, click));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r7"));
        await daemon.send(screenRequest("r8", "s1", id, screenshot));
        await passes(daemon, senju, "r8");
        await daemon.send(screenRequest("r9", "s2", id, click));
        await passes(daemon, senju, "r9");

        // Operating once while s2 operates: held.
        await sessions(ask("p3", "operate", false));
        await answer("d", "s1", "p3", "allow");
        await daemon.send(screenRequest("r10", "s1", id, click, "p3"));
        Assert.Equal("held", await refusedOf(daemon, "r10"));
        // With a holder, "allow" is not offered: one answered anyway lets nothing go.
        await sessions(ask("p4", "operate", true));
        await answer("e", "s1", "p4", "allow");
        await daemon.send(screenRequest("r11", "s1", id, click, "p4"));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r11"));

        // screen.revoke takes s2's grant and its operating back.
        await browser.send(m(("type", "screen.revoke"), ("requestId", "f"), ("machine", machine), ("sessionId", "s2"), ("device", id)));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True(s.GetValueOrDefault("operator") is null, $"revoked: {asJSON(s)}");
        await daemon.next("screen.revoke");
        await daemon.send(screenRequest("r12", "s2", id, click));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r12"));

        // The Senju stopping forgets every grant of it: s1's viewing too.
        await senju.send(senjuStatus(true));
        await browser.next("senju");
        await senju.send(senjuStatus(false));
        await browser.next("senju");
        await daemon.send(screenRequest("r13", "s1", id, screenshot));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r13"));

        // The session's end forgets its grants.
        await browser.send(m(("type", "screen.grant"), ("requestId", "g"), ("machine", machine), ("sessionId", "s2"), ("device", id), ("level", "operate")));
        await browser.next("senju");
        await daemon.next("screen.grant");
        await daemon.send(screenRequest("r14", "s2", id, click));
        await passes(daemon, senju, "r14");
        await daemon.send(m(("type", "sessions"), ("sessions", l())));
        s = senjuOf(await browser.next("senju"), id);
        Assert.True(s.GetValueOrDefault("operator") is null, $"ended: {asJSON(s)}");
        await daemon.send(screenRequest("r15", "s2", id, click));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r15"));
    }

    // What was recorded lasts while the gasho-daemon's connection does: one that says hello again starts with nothing.
    [Fact]
    public async Task TestAGashoDaemonConnectingAgainStartsWithNoGrant()
    {
        var ct = TestContext.Current.CancellationToken;
        await using var h = await hubT.start();
        var (machine, daemonToken) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        await browser.next("snapshot");
        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", daemonToken), ("daemonVersion", "1.91.0")));
        await daemon.next("welcome");
        await daemonKnowsSenju(daemon);
        await browser.next("machine");
        var (id, token) = await pairSenju(h, "desktop");
        var senju = await connectSenju(h, id, token);
        await daemon.send(m(("type", "sessions"), ("sessions", l(m(("sessionId", "s1"), ("cwd", "/home/rg"), ("status", "busy"), ("managed", true))))));
        await browser.next("machine");
        await browser.send(m(("type", "screen.grant"), ("requestId", "a"), ("machine", machine), ("sessionId", "s1"), ("device", id), ("level", "view")));
        await daemon.next("screen.grant");
        await daemon.send(screenRequest("r1", "s1", id, screenshot));
        await passes(daemon, senju, "r1");

        // Its connection is cut and it says hello again: the grant is gone (gasho-daemon asks the person again).
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", ct);
        await browser.next("machine");
        daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", daemonToken), ("daemonVersion", "1.91.0")));
        await daemon.next("welcome");
        await daemonKnowsSenju(daemon);
        await daemon.send(screenRequest("r2", "s1", id, screenshot));
        Assert.Equal("notAllowed", await refusedOf(daemon, "r2"));
    }

    // While the Beta feature senju is Off, nothing is done: Senjus are closed, commands are not relayed, nothing is
    // told.
    [Fact]
    public async Task TestNothingIsDoneWhileTheBetaFeatureSenjuIsOff()
    {
        await using var h = await hubT.start();
        var (_, daemon, browser, cookie) = await senjuDaemon(h);
        var (id, token) = await pairSenju(h, "desktop");
        var senju = await connectSenju(h, id, token);
        await browser.next("senju");

        await browser.send(m(("type", "beta.set"), ("requestId", "a"), ("id", "senju"), ("on", false)));
        await HeadingsTests.resultOf(browser, "a");
        Assert.Equal((int)relay.CloseSenjuDisabled, (await senju.closed()).Code);
        var b = await daemon.next("beta");
        Assert.True(!((List<object?>)b["enabled"]!).Contains("senju"), $"daemon: {asJSON(b)}");
        var again = await senjuSays(h, id, token);
        Assert.True((await again.closed()).Code == (int)relay.CloseSenjuDisabled, "a Senju is taken while Off");
        await daemon.send(screenRequest("r1", "s1", id, screenshot));
        await daemon.send(m(("type", "worktree.name"), ("requestId", "w"), ("path", "/home/rg/x"), ("name", "x")));
        var got = await daemon.next("screen.result", "worktree.name.result");
        Assert.True((string?)got["type"] == "worktree.name.result", $"relayed while Off: {asJSON(got)}");
        await browser.send(m(("type", "senju.policy.set"), ("requestId", "b"), ("device", id), ("policy", "operate")));
        var r = await HeadingsTests.resultOf(browser, "b");
        Assert.True(Equals(r["ok"], false), $"policy.set while Off: {asJSON(r)}");
        await browser.notSent("senju");
        var page = await h.dial("/ws/client", cookie);
        var snapshot = await page.next("snapshot");
        Assert.True(!snapshot.ContainsKey("senju"), $"snapshot: {asJSON(snapshot.GetValueOrDefault("senju"))}");

        // On again: Senjus are taken, and everyone is told them.
        await browser.send(m(("type", "beta.set"), ("requestId", "c"), ("id", "senju"), ("on", null)));
        var s = senjuOf(await browser.next("senju"), id);
        Assert.True(Equals(s["connected"], false), $"on again: {asJSON(s)}");
        await daemon.next("senju");
        await connectSenju(h, id, token);
    }
}
