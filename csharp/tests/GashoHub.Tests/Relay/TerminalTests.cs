// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/terminal_test.go: the terminals a plugin opens, through the relay. They wait for the sessions and
// capabilities of a gasho-daemon (4rtofl/Gasho.Hub#208), the plugins found on disk (4rtofl/Gasho.Hub#211) and the
// plugins of the relay (4rtofl/Gasho.Hub#215). The second working server is made with package store, not with
// /api/pair (4rtofl/Gasho.Hub#210's).

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using Gasho.Hub.Plugins;
using Gasho.Hub.Relay;

public sealed class TerminalTests
{
    const string waits = "waits for 4rtofl/Gasho.Hub#208, 4rtofl/Gasho.Hub#211 and 4rtofl/Gasho.Hub#215";

    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    /// <summary>The relay started with two plugins: shell, with the permission terminal, and plain, without it. Their
    /// folder is dir's.</summary>
    static async Task<hubT> withPlugins(T dir)
    {
        string root = dir.TempDir();
        foreach (var (id, extra) in new Dictionary<string, string> { ["shell"] = ""","permissions":["terminal"]""", ["plain"] = "" })
        {
            string folder = Path.Combine(root, "plugins", id);
            Directory.CreateDirectory(folder);
            string manifest = """{"id":"ID","name":"NAME","version":"1.0.0","api":"1.22","web":{"js":"web.js"}EXTRA}"""
                .Replace("ID", id, StringComparison.Ordinal).Replace("NAME", char.ToUpperInvariant(id[0]) + id[1..], StringComparison.Ordinal)
                .Replace("EXTRA", extra, StringComparison.Ordinal);
            foreach (var (name, data) in new Dictionary<string, string> { ["gasho-plugin.json"] = manifest, ["web.js"] = "export default {}" })
            {
                File.WriteAllText(Path.Combine(folder, name), data);
            }
        }
        var registry = plugins.NewRegistry(Path.Combine(root, "plugins"), Path.Combine(root, "cache"));
        registry.Scan();
        foreach (string id in (string[])["shell", "plain"])
        {
            var e = registry.Get(id);
            Assert.True(e is { Revision: not null }, $"plugin {id}: {e}");
        }
        return await hubT.start(new relay.Sources { Plugins = registry });
    }

    /// <summary>Another browser's page, with the cookie of a registered one.</summary>
    static async Task<peer> browserOf(hubT h, string cookie)
    {
        var b = await h.dial("/ws/client", cookie);
        await b.next("snapshot");
        return b;
    }

    /// <summary>Opens a terminal of the session s1 from a browser, through to the working server: its id.</summary>
    static async Task<string> open(string machine, peer browser, peer daemon, string rid)
    {
        await browser.send(m(("type", "terminal.open"), ("requestId", rid), ("plugin", "shell"), ("machine", machine), ("sessionId", "s1"), ("cols", 80), ("rows", 24)));
        var opening = await daemon.next("terminal.open");
        string id = opening.GetValueOrDefault("terminal") as string ?? "";
        Assert.True(id != "" && (string?)opening["sessionId"] == "s1" && Equals(opening["cols"], 80.0) && Equals(opening["rows"], 24.0), $"terminal.open: {asJSON(opening)}");
        await daemon.send(m(("type", "terminal.opened"), ("terminal", id)));
        var r = await browser.next("terminal.opened");
        Assert.True((string?)r["requestId"] == rid && (string?)r["terminal"] == id && (string?)r["machine"] == machine && r.GetValueOrDefault("error") is null, $"terminal.opened: {asJSON(r)}");
        return id;
    }

    /// <summary>The browser's next event of the operations log of the name.</summary>
    static async Task<Dictionary<string, object?>> @event(peer p, string name)
    {
        while (true)
        {
            var e = o((await p.next("event"))["event"]);
            if ((string?)e["event"] == name)
            {
                return e;
            }
        }
    }

    /// <summary>Reads a browser's messages up to its next pong: none of them is of the type.</summary>
    static async Task nothingBefore(peer p, string typ)
    {
        await p.send(m(("type", "ping")));
        var until = DateTime.UtcNow + TimeSpan.FromSeconds(5);
        while (true)
        {
            var left = until - DateTime.UtcNow;
            var got = (Dictionary<string, object?>)json.Unmarshal(await p.nextText(left > TimeSpan.Zero ? left : TimeSpan.FromMilliseconds(1)))!;
            string? type = got.GetValueOrDefault("type") as string;
            Assert.False(type == typ, $"got {asJSON(got)}");
            if (type == "pong")
            {
                return;
            }
        }
    }

    [Fact(Skip = waits)]
    public async Task TestTerminalsGoOnlyToTheBrowsersThatOpenedThem()
    {
        using var dir = new T();
        await using var h = await withPlugins(dir);
        var ct = TestContext.Current.CancellationToken;
        var (machine, daemon, a, cookie) = await h.registered("1.0.0");
        await daemon.send(m(("type", "sessions"), ("sessions", l(m(("sessionId", "s1"), ("cwd", "/home/rg/repos/Bobert"), ("status", "idle"), ("managed", true))))));
        await a.next("machine");
        async Task<Dictionary<string, object?>> openFrom(peer p, string rid, string plugin)
        {
            await p.send(m(("type", "terminal.open"), ("requestId", rid), ("plugin", plugin), ("machine", machine), ("sessionId", "s1"), ("cols", 80), ("rows", 24)));
            return await p.next("terminal.opened");
        }

        // A gasho-daemon that does not say it has terminals is to be updated.
        var r = await openFrom(a, "old", "shell");
        Assert.True((string?)r["requestId"] == "old" && (string?)r["error"] == "この working server の gasho-daemon は古いため、ターミナルを開けません。gasho-daemon を更新してください。", $"old daemon: {asJSON(r)}");
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canTerminal", true)));
        var machineOf = o((await a.next("machine"))["machine"]);
        Assert.True(Equals(machineOf["canTerminal"], true), $"canTerminal: {asJSON(machineOf)}");
        // A plugin without the permission terminal, or none, cannot open one.
        r = await openFrom(a, "plain", "plain");
        Assert.True((string?)r["error"] == "Plain には、ターミナルを開く権限（terminal）がありません。", $"plain: {asJSON(r)}");
        r = await openFrom(a, "none", "nope");
        Assert.True((string?)r["error"] == "このプラグインはありません。", $"none: {asJSON(r)}");
        await a.send(m(("type", "terminal.open"), ("requestId", "big"), ("plugin", "shell"), ("machine", machine), ("sessionId", "s1"), ("cols", 80), ("rows", 1000)));
        r = await a.next("terminal.opened");
        Assert.True(((string)r["error"]!).StartsWith("端末の大きさは", StringComparison.Ordinal), $"size: {asJSON(r)}");

        // Opened: recorded, and relayed with an id of the relay's; two browsers have one each, a third none.
        var (b, c) = (await browserOf(h, cookie), await browserOf(h, cookie));
        await a.send(m(("type", "terminal.open"), ("requestId", "a1"), ("plugin", "shell"), ("machine", machine), ("sessionId", "s1"), ("cols", 80), ("rows", 24)));
        var e = await @event(a, "Gasho:terminal.open");
        Assert.True(((string)e["summary"]!).StartsWith("Shell：/home/rg/repos/Bobert (by ", StringComparison.Ordinal), $"audit: {asJSON(e)}");
        var opening = await daemon.next("terminal.open");
        string ta = (string)opening["terminal"]!;
        await daemon.send(m(("type", "terminal.opened"), ("terminal", ta)));
        r = await a.next("terminal.opened");
        Assert.True((string?)r["requestId"] == "a1" && (string?)r["terminal"] == ta, $"opened: {asJSON(r)}");
        string tb = await open(machine, b, daemon, "b1");
        Assert.False(ta == tb, "one id for two opens");
        await daemon.send(m(("type", "terminal.output"), ("terminal", tb), ("data", "\u001b[2Jb"), ("reset", true)));
        await daemon.send(m(("type", "terminal.output"), ("terminal", ta), ("data", "\u001b[2Ja"), ("reset", true)));
        var output = await a.next("terminal.output");
        Assert.True((string?)output["terminal"] == ta && (string?)output["data"] == "\u001b[2Ja" && Equals(output["reset"], true), $"a's output: {asJSON(output)}");
        output = await b.next("terminal.output");
        Assert.True((string?)output["terminal"] == tb && (string?)output["data"] == "\u001b[2Jb", $"b's output: {asJSON(output)}");
        await nothingBefore(c, "terminal.output");
        await nothingBefore(a, "terminal.output");

        // Keys and sizes go to the working server from the browser that opened the terminal only; keys are not
        // recorded.
        await b.send(m(("type", "terminal.input"), ("terminal", ta), ("data", "not b's")));
        await a.send(m(("type", "terminal.input"), ("terminal", ta), ("data", "secret-password\r")));
        var input = await daemon.next("terminal.input");
        Assert.True((string?)input["terminal"] == ta && (string?)input["data"] == "secret-password\r", $"input: {asJSON(input)}");
        await b.send(m(("type", "terminal.input"), ("terminal", tb), ("data", "ls\t")));
        input = await daemon.next("terminal.input");
        Assert.True((string?)input["terminal"] == tb && (string?)input["data"] == "ls\t", $"b's input: {asJSON(input)}");
        await a.send(m(("type", "terminal.resize"), ("terminal", ta), ("cols", 0), ("rows", 24)));
        await a.send(m(("type", "terminal.resize"), ("terminal", ta), ("cols", 100), ("rows", 30)));
        var resize = await daemon.next("terminal.resize");
        Assert.True((string?)resize["terminal"] == ta && Equals(resize["cols"], 100.0) && Equals(resize["rows"], 30.0), $"resize: {asJSON(resize)}");
        long n = db.SelectOne<long>(h.App.DB, "SELECT COUNT(*) FROM events WHERE data LIKE '%secret%' OR data LIKE '%ls\t%'");
        Assert.True(n == 0, $"keys recorded: {n}");

        // Closed: recorded; the shell goes on, and nothing more comes to the browser.
        await a.send(m(("type", "terminal.close"), ("terminal", ta)));
        await @event(a, "Gasho:terminal.close");
        var close = await daemon.next("terminal.close");
        Assert.True((string?)close["terminal"] == ta, $"close: {asJSON(close)}");
        await daemon.send(m(("type", "terminal.output"), ("terminal", ta), ("data", "late")));
        await nothingBefore(a, "terminal.output");

        // Ended: recorded; gasho-daemon says it exited.
        await b.send(m(("type", "terminal.end"), ("terminal", tb)));
        await @event(b, "Gasho:terminal.end");
        await daemon.next("terminal.end");
        await daemon.send(m(("type", "terminal.exit"), ("terminal", tb), ("code", 0)));
        var exit = await b.next("terminal.exit");
        Assert.True((string?)exit["terminal"] == tb && Equals(exit["code"], 0.0), $"exit: {asJSON(exit)}");

        // A plugin disabled can open none, and its terminals close.
        string tc = await open(machine, c, daemon, "c1");
        await a.send(m(("type", "plugin.enable"), ("requestId", "off"), ("plugin", "shell"), ("enabled", false)));
        exit = await c.next("terminal.exit");
        Assert.True((string?)exit["terminal"] == tc && (string?)exit["error"] == "Shell は無効になっています。", $"disabled: {asJSON(exit)}");
        close = await daemon.next("terminal.close");
        Assert.True((string?)close["terminal"] == tc, $"disabled close: {asJSON(close)}");
        r = await openFrom(c, "c2", "shell");
        Assert.True((string?)r["error"] == "Shell は無効になっています。", $"open disabled: {asJSON(r)}");
        // Enabled again before another page opens one: what two connections send is not taken in a fixed order, so its
        // answer is waited for (not the answer to "off", still unread).
        await a.send(m(("type", "plugin.enable"), ("requestId", "on"), ("plugin", "shell"), ("enabled", true)));
        while ((string?)(await a.next("plugin.result"))["requestId"] != "on")
        {
        }

        // A page that goes closes its terminals; a working server that goes ends them.
        tc = await open(machine, c, daemon, "c3");
        await c.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", ct);
        close = await daemon.next("terminal.close");
        Assert.True((string?)close["terminal"] == tc, $"page gone: {asJSON(close)}");
        ta = await open(machine, a, daemon, "a2");
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", ct);
        exit = await a.next("terminal.exit");
        Assert.True((string?)exit["terminal"] == ta && (string?)exit["error"] == "working server との接続が切れました。", $"daemon gone: {asJSON(exit)}");
    }

    // A browser that does not keep up with a terminal's output loses some of it, and is drawn the screen again once it
    // has caught up; meanwhile the relay goes on for every other browser.
    [Fact(Skip = waits)]
    public async Task TestATerminalsOutputHoldsUpNothingElse()
    {
        using var dir = new T();
        await using var h = await withPlugins(dir);
        var ct = TestContext.Current.CancellationToken;
        var (machine, daemon, slow, cookie) = await h.registered("1.0.0");
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canTerminal", true)));
        await slow.next("machine");
        string id = await open(machine, slow, daemon, "s");
        var fast = await browserOf(h, cookie);

        // The slow browser reads nothing while gasho-daemon sends 24 MB of output.
        string chunk = string.Concat(Enumerable.Repeat("y\r\n", (64 << 10) / 3));
        var flooded = Task.Run(async () =>
        {
            byte[] msg = json.Marshal(m(("type", "terminal.output"), ("terminal", id), ("data", chunk)));
            for (int i = 0; i < 384; i++)
            {
                await daemon.c.SendAsync(msg, WebSocketMessageType.Text, true, CancellationToken.None);
            }
        }, ct);
        // Meanwhile another working server's session is relayed to the other browser, and it is answered, at once.
        var (otherID, otherToken) = h.machine("mac");
        var second = await h.dial("/ws/daemon");
        await second.send(m(("type", "hello"), ("machineId", otherID), ("token", otherToken), ("daemonVersion", "1.0.0")));
        await second.next("welcome");
        var slowest = TimeSpan.Zero;
        int rounds = 0;
        for (bool done = false; !done;)
        {
            if (flooded.IsCompleted)
            {
                await flooded;
                done = true;
            }
            var start = DateTime.UtcNow;
            await second.send(m(("type", "transcript.append"), ("sessionId", "s2"), ("entries", l())));
            await fast.next("transcript.append");
            await fast.send(m(("type", "ping")));
            await fast.next("pong");
            var took = DateTime.UtcNow - start;
            slowest = took > slowest ? took : slowest;
            rounds++;
        }
        TestContext.Current.TestOutputHelper?.WriteLine($"the slowest: {slowest} ({rounds} rounds)");
        Assert.True(slowest <= TimeSpan.FromMilliseconds(300), $"the relay was held up {slowest}");

        // Once the slow browser reads what it was sent, gasho-daemon is asked to draw the terminal again, and what it
        // draws reaches the browser.
        var got = Task.Run(async () =>
        {
            var until = DateTime.UtcNow + TimeSpan.FromSeconds(20);
            try
            {
                while (true)
                {
                    var left = until - DateTime.UtcNow;
                    var msg = (Dictionary<string, object?>)json.Unmarshal(await slow.nextText(left > TimeSpan.Zero ? left : TimeSpan.FromMilliseconds(1)))!;
                    if ((string?)msg.GetValueOrDefault("type") == "terminal.output" && Equals(msg.GetValueOrDefault("reset"), true))
                    {
                        return msg;
                    }
                }
            }
            catch (OperationCanceledException)
            {
                return null;
            }
        }, ct);
        var redraw = await daemon.next("terminal.redraw");
        Assert.True((string?)redraw["terminal"] == id, $"redraw: {asJSON(redraw)}");
        await daemon.send(m(("type", "terminal.output"), ("terminal", id), ("data", "screen"), ("reset", true)));
        var drawn = await got;
        Assert.True(drawn is not null && (string?)drawn["data"] == "screen", $"drawn again: {asJSON(drawn)}");
    }
}
