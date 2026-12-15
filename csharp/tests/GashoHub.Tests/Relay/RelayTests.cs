// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/relay_test.go: what the skeleton of the relay does (4rtofl/Gasho.Hub#221). The devices are made
// with package store here, not with /api/pair as Go's tests do (the API is 4rtofl/Gasho.Hub#210's).

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using System.Text;
using Gasho.Hub.App;
using Gasho.Hub.Beta;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.Json;
using Gasho.Hub.Relay;
using Gasho.Hub.Serve;
using Gasho.Hub.Store;
using Gasho.Hub.Version;
using Gasho.Hub.Ws;

/// <summary>A Gasho server for a test (relay_test.go's hubT): hub.db of its own, the relay, and the server they answer
/// on.</summary>
sealed class hubT : IAsyncDisposable
{
    readonly T t = new();
    readonly CancellationTokenSource stopping = new();
    readonly List<ClientWebSocket> peers = [];
    readonly List<TestServer> servers = [];
    readonly List<relay.Hub> hubs = [];
    internal app.App App { get; private set; } = null!;
    internal relay.Hub Hub { get; private set; } = null!;
    internal relay.Sources Src { get; private set; }

    /// <summary>The file of hub.db.</summary>
    internal string DBFile { get; private set; } = "";

    TestServer server = null!;

    /// <summary>start, and startWith: with what the relay hands on from other features.</summary>
    internal static async Task<hubT> start(relay.Sources src = default)
    {
        var h = new hubT { Src = src };
        h.DBFile = Path.Combine(h.t.TempDir(), "hub.db");
        h.App = app.New(h.DBFile);
        app.Migrate(h.App);
        await h.listen(relay.New(h.App.DB, src));
        return h;
    }

    async Task listen(relay.Hub hub)
    {
        Hub = hub;
        hubs.Add(hub);
        var r = new ws.Relay { Context = stopping.Token, Serve = hub.Serve };
        server = await TestServer.Start(serve.Handler(App.ServeHTTP, r.ServeHTTP, new files.Files { WebPort = 7740 }.ServeHTTP));
        servers.Add(server);
    }

    /// <summary>The relay started again on the same hub.db, as when gasho-hub restarts; the one before stops. The list
    /// of the Beta features stays.</summary>
    internal async Task restart()
    {
        Hub.Stop();
        await listen(relay.New(App.DB, new relay.Sources { Beta = Src.Beta }));
    }

    /// <summary>A working server registered: its id and token (made with package store, as /api/pair is
    /// 4rtofl/Gasho.Hub#210's).</summary>
    internal (string ID, string Token) machine(string name)
    {
        var (d, token) = store.CreateDevice(App.DB, store.Machine, name, relay.now());
        return (d.ID, token);
    }

    /// <summary>A browser registered: its id and its cookie.</summary>
    internal (string ID, string Cookie) browser(string name)
    {
        var (d, token) = store.CreateDevice(App.DB, store.Browser, name, relay.now());
        return (d.ID, $"gasho_device={d.ID}.{token}");
    }

    /// <summary>http://127.0.0.1:port of the server.</summary>
    internal string URL => server.URL;

    /// <summary>A pairing code, issued as the command line issues one.</summary>
    internal string code() => store.CreatePairingCode(App.DB, "cli", relay.now()).Code;

    internal async Task<peer> dial(string path, string? cookie = null)
    {
        var c = TestServer.Client();
        c.Options.KeepAliveInterval = TimeSpan.Zero;
        if (cookie is not null)
        {
            c.Options.SetRequestHeader("Cookie", cookie);
        }
        peers.Add(c);
        await c.ConnectAsync(new Uri(server.WS + path), TestContext.Current.CancellationToken);
        return new peer(c);
    }

    /// <summary>A working server said hello and a browser connected, both registered.</summary>
    internal async Task<(string Machine, peer Daemon, peer Browser, string Cookie)> registered(string version)
    {
        var (machine, token) = this.machine("ubuntu");
        var (_, cookie) = browser("iPhone");
        var b = await dial("/ws/client", cookie);
        var snapshot = await b.next("snapshot");
        Assert.Equal(true, snapshot["heartbeat"]);
        Assert.Equal("claude", ((Dictionary<string, object?>)snapshot["server"]!)["defaultAgent"]);
        var daemon = await dial("/ws/daemon");
        await daemon.send(peer.m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", version)));
        await daemon.next("welcome");
        await daemon.next("plugins");
        await b.next("machine");
        return (machine, daemon, b, cookie);
    }

    /// <summary>Makes the writes of what the relay keeps of what passes through it fail, as on a full disk, or work
    /// again.</summary>
    internal void failWrites(bool fail)
    {
        foreach (string table in (string[])["machines", "devices", "events", "notifications", "token_days"])
        {
            foreach (string op in (string[])["INSERT", "UPDATE", "DELETE"])
            {
                string name = "fail_" + table + "_" + op.ToLowerInvariant();
                string q = "DROP TRIGGER " + name;
                if (fail)
                {
                    q = "CREATE TRIGGER " + name + " BEFORE " + op + " ON " + table + " BEGIN SELECT RAISE(ABORT, 'database or disk is full'); END";
                }
                db.Unprepared(App.DB, q);
            }
        }
    }

    public async ValueTask DisposeAsync()
    {
        foreach (var hub in hubs)
        {
            hub.Stop();
        }
        foreach (var c in peers)
        {
            c.Abort();
            c.Dispose();
        }
        await stopping.CancelAsync();
        foreach (var s in servers)
        {
            await s.DisposeAsync();
        }
        App.Dispose();
        t.Dispose();
    }
}

/// <summary>A peer of the relay: a gasho-daemon or a browser.</summary>
sealed class peer(ClientWebSocket c)
{
    internal readonly ClientWebSocket c = c;

    internal Task send(Dictionary<string, object?> m) =>
        c.SendAsync(json.Stringify(m), WebSocketMessageType.Text, true, TestContext.Current.CancellationToken);

    /// <summary>The next message, as it came.</summary>
    internal async Task<string> nextText(TimeSpan within)
    {
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);
        cts.CancelAfter(within);
        var buffer = new byte[1 << 16];
        var data = new MemoryStream();
        while (true)
        {
            var r = await c.ReceiveAsync(buffer, cts.Token);
            if (r.MessageType == WebSocketMessageType.Close)
            {
                Assert.Fail($"closed: {r.CloseStatus} {r.CloseStatusDescription}");
            }
            data.Write(buffer, 0, r.Count);
            if (r.EndOfMessage)
            {
                return Encoding.UTF8.GetString(data.ToArray());
            }
        }
    }

    /// <summary>The next message of one of the types ("": of any type).</summary>
    internal Task<Dictionary<string, object?>> next(params string[] types) => nextWithin(TimeSpan.FromSeconds(5), types);

    /// <summary>next, waiting for it up to d.</summary>
    internal async Task<Dictionary<string, object?>> nextWithin(TimeSpan d, params string[] types)
    {
        var until = DateTime.UtcNow + d;
        while (true)
        {
            var left = until - DateTime.UtcNow;
            var m = (Dictionary<string, object?>)json.Unmarshal(await nextText(left > TimeSpan.Zero ? left : TimeSpan.FromMilliseconds(1)))!;
            if (types.Contains("") || (m.GetValueOrDefault("type") is string t && types.Contains(t)))
            {
                return m;
            }
        }
    }

    /// <summary>Pings and reads up to the pong: what was sent to the peer before it (all that was taken before the
    /// ping) holds no message of the type.</summary>
    internal async Task notSent(string type)
    {
        await send(m(("type", "ping")));
        while (true)
        {
            var got = await next("");
            Assert.NotEqual(type, got["type"]);
            if ((string?)got["type"] == "pong")
            {
                return;
            }
        }
    }

    /// <summary>The close code the peer got, and its reason.</summary>
    internal async Task<(int Code, string Reason)> closed()
    {
        using var cts = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);
        cts.CancelAfter(TimeSpan.FromSeconds(5));
        var buffer = new byte[1 << 16];
        try
        {
            while (true)
            {
                var r = await c.ReceiveAsync(buffer, cts.Token);
                if (r.MessageType == WebSocketMessageType.Close)
                {
                    return ((int)r.CloseStatus!, r.CloseStatusDescription ?? "");
                }
            }
        }
        catch (WebSocketException)
        {
            return (-1, "");
        }
    }

    /// <summary>What a value is written as (relay_test.go's asJSON).</summary>
    internal static string asJSON(object? v) => Encoding.UTF8.GetString(json.Marshal(v));

    internal static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs)
    {
        var d = new Dictionary<string, object?>();
        foreach (var (k, v) in pairs)
        {
            d[k] = v;
        }
        return d;
    }
}

public sealed class RelayTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static Dictionary<string, object?> d(object? v) => (Dictionary<string, object?>)v!;

    static List<object?> l(object? v) => (List<object?>)v!;

    [Fact]
    public async Task TestTheRelay()
    {
        await using var h = await hubT.start();
        var (machine, token) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");

        // Not registered: a browser without its cookie, a daemon with a wrong token or without hello.
        Assert.Equal((4401, "this browser is not registered"), await (await h.dial("/ws/client")).closed());
        var p = await h.dial("/ws/daemon");
        await p.send(m(("type", "hello"), ("machineId", machine), ("token", "wrong")));
        Assert.Equal((4001, "invalid credentials"), await p.closed());
        p = await h.dial("/ws/daemon");
        await p.send(m(("type", "sessions"), ("sessions", new List<object?>())));
        Assert.Equal((4001, "hello first"), await p.closed());

        var browser = await h.dial("/ws/client", cookie);
        // A working server registered after the relay started is known once it says hello, as in the Rust gasho-hub.
        var snapshot = await browser.next("snapshot");
        Assert.Empty(l(snapshot["machines"]));
        // Offline: answered at once.
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 50)));
        Assert.Equal("working server がオフラインです。", (await browser.next("transcript.page"))["error"]);

        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "0.41.0")));
        await daemon.next("welcome");
        var got = d((await browser.next("machine"))["machine"]);
        Assert.True(got["connected"] is true && (string?)got["daemonVersion"] == "0.41.0", peer.asJSON(got));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { m(("sessionId", "s1"), ("cwd", "/x"), ("status", "idle")) })));
        Assert.Single(l(d((await browser.next("machine"))["machine"])["sessions"]));

        // A hook reaches the browser with its machine.
        await daemon.send(m(("type", "hook"), ("event", m(("sessionId", "s1"), ("event", "PreToolUse"), ("at", 1765000000000), ("toolName", "Bash")))));
        var @event = d((await browser.next("event"))["event"]);
        Assert.True((string?)@event["machine"] == machine && (string?)@event["toolName"] == "Bash", peer.asJSON(@event));

        // transcript.get to the working server, and its page back, 15 MB included.
        string big = new('a', 15 << 20);
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 9999), ("before", 10)));
        var get = await daemon.next("transcript.get");
        Assert.True(get["limit"] is 500.0 && get["before"] is 10.0 && (string?)get["sessionId"] == "s1" && get["requestId"] is not null, peer.asJSON(get));
        var entry = m(("uuid", "u1"), ("role", "assistant"), ("blocks", new List<object?> { m(("type", "text"), ("text", big)) }));
        await daemon.send(m(("type", "transcript.page"), ("requestId", get["requestId"]), ("sessionId", "s1"), ("entries", new List<object?> { entry }), ("start", 0), ("total", 1)));
        var page = await browser.nextWithin(TimeSpan.FromSeconds(20), "transcript.page");
        Assert.True((string?)page["machine"] == machine && !page.ContainsKey("requestId") && (string?)d(l(d(l(page["entries"])[0])["blocks"])[0])["text"] == big,
            $"transcript.page: {l(page["entries"]).Count} entries");
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 1.5)));
        Assert.Equal("読む範囲の指定が正しくありません。", (await browser.next("transcript.page"))["error"]);

        // A request under way when the working server goes is answered.
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 5)));
        await daemon.next("transcript.get");
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        Assert.Equal(false, d((await browser.next("machine"))["machine"])["connected"]);
        Assert.Equal("working server との接続が切れました。", (await browser.next("transcript.page"))["error"]);
    }

    // Text that is not UTF-8 is a frame the relay cannot take: the connection is closed with 1007, as the Rust
    // gasho-hub's WebSocket closed it (relay/conn.go); a working server's so is gone offline. Binary is read as JSON as
    // text is.
    [Fact]
    public async Task TestTextThatIsNotUTF8IsClosedWith1007()
    {
        var ct = TestContext.Current.CancellationToken;
        await using var h = await hubT.start();
        var (_, daemon, browser, cookie) = await h.registered("0.41.0");
        await browser.c.SendAsync(new byte[] { 0x7B, 0xFF, 0x7D }, WebSocketMessageType.Text, true, ct);
        Assert.Equal((1007, ""), await browser.closed());

        var other = await h.dial("/ws/client", cookie);
        await other.next("snapshot");
        await other.c.SendAsync(Encoding.UTF8.GetBytes("{\"type\":\"ping\"}"), WebSocketMessageType.Binary, true, ct);
        await other.next("pong");
        await daemon.c.SendAsync(new byte[] { 0xC3 }, WebSocketMessageType.Text, true, ct);
        Assert.Equal((1007, ""), await daemon.closed());
        // The close handshake done (the relay waits for it, as coder/websocket's Close does), the machine is offline.
        await daemon.c.CloseOutputAsync(WebSocketCloseStatus.NormalClosure, "", ct);
        Assert.Equal(false, d((await other.next("machine"))["machine"])["connected"]);
    }

    // The hooks of tools are not kept in hub.db (4rtofl/Gasho.Epic#44). While gasho-hub runs, a browser that connects is
    // given them among the other events, by their time; once it restarts they are gone, and the other hooks and the
    // operations are still there.
    [Fact]
    public async Task TestHooksOfToolsAreGivenWhileTheRelayRunsButNotKept()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("0.41.0");
        const long at = 1765000000000;
        async Task hook(string @event, long at)
        {
            await daemon.send(m(("type", "hook"), ("event", m(("sessionId", "s1"), ("event", @event), ("at", at)))));
            var got = d((await browser.next("event"))["event"]);
            Assert.True((string?)got["event"] == @event && (string?)got["machine"] == machine, peer.asJSON(got));
        }
        await hook("UserPromptSubmit", at);
        await hook("PreToolUse", at + 1);
        // An operation, as a relayed command records it.
        store.AddEvent(h.App.DB, m(("machine", machine), ("sessionId", "s1"), ("event", "Gasho:session.input"), ("at", at + 2)));
        await hook("PostToolUse", at + 3);
        // Told after the Stop, though it happened before it.
        await hook("Stop", at + 5);
        await hook("PostToolUseFailure", at + 4);

        static string[] names(object? events) => [.. l(events).Select(e => (string)d(e)["event"]!)];
        async Task<Dictionary<string, object?>> snapshot() => await (await h.dial("/ws/client", cookie)).next("snapshot");
        Assert.Equal(["UserPromptSubmit", "Gasho:session.input", "Stop"], db.Select<string>(h.App.DB, "SELECT event FROM events ORDER BY at"));
        Assert.Equal(["UserPromptSubmit", "PreToolUse", "Gasho:session.input", "PostToolUse", "PostToolUseFailure", "Stop"], names((await snapshot())["events"]));

        await h.restart();
        var again = await snapshot();
        Assert.Equal(["UserPromptSubmit", "Gasho:session.input", "Stop"], names(again["events"]));
        Assert.Equal(["Gasho:session.input"], names(again["operations"]));
    }

    // A screen that asks for the latest operations only (?operations=latest) is sent 20 of them, and the times of the
    // instructions of 48 hours (sentAt): counted as the screen counts them (sentTrend of Gasho.Web), they are what it
    // counted among the operations of 48 hours, which a screen that does not ask is still sent (4rtofl/Gasho.Epic#45).
    [Fact]
    public async Task TestAScreenThatAsksForTheLatestOperationsCountsTheInstructionsFromTheirTimes()
    {
        await using var h = await hubT.start();
        var (machine, _, _, cookie) = await h.registered("0.41.0");
        const long hour = 3_600_000;
        long @base = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        void add(string @event, long at) => store.AddEvent(h.App.DB, m(("machine", machine), ("sessionId", "s1"), ("event", @event), ("at", at)));
        var inputs = new List<long>();
        // One too old to count, one of the 24 hours before, then six of the last 24 hours.
        foreach (long ago in (long[])[50 * hour, 30 * hour, 23 * hour + 30 * 60_000, 21 * hour, 15 * hour, 9 * hour, 3 * hour, hour])
        {
            add("Gasho:session.input", @base - ago);
            if (ago < 48 * hour)
            {
                inputs.Add(@base - ago);
            }
        }
        for (long i = 0; i < 30; i++)
        {
            add("Gasho:session.rename", @base - 50 * 60_000 + i * 60_000);
        }
        add("Stop", @base - 10 * 60_000);

        async Task<Dictionary<string, object?>> snapshot(string path) => await (await h.dial(path, cookie)).next("snapshot");
        var whole = await snapshot("/ws/client");
        var latest = await snapshot("/ws/client?operations=latest");

        var all = l(whole["operations"]);
        Assert.True(!whole.ContainsKey("sentAt") && all.Count == 37, $"a screen that does not ask: {all.Count} operations");
        Assert.Equal(peer.asJSON(all[^20..]), peer.asJSON(latest["operations"]));
        var sentAt = l(latest["sentAt"]).Select(at => (long)(double)at!).ToList();
        Assert.Equal(inputs, sentAt);

        var counted = all.Select(d).Where(e => (string?)e["event"] == "Gasho:session.input").Select(e => (long)(double)e["at"]!).ToList();
        // At the snapshot, and as the screen's clock goes on (the steps move with it).
        foreach (long now in (long[])[@base, @base + 90 * 60_000, @base + 5 * hour])
        {
            var (want, wantPrevious) = sentTrend(counted, now);
            var (got, gotPrevious) = sentTrend(sentAt, now);
            Assert.True(want.SequenceEqual(got) && wantPrevious == gotPrevious, $"at +{now - @base}ms: {string.Join(",", got)} {gotPrevious}, counted among the operations {string.Join(",", want)} {wantPrevious}");
        }
        var (trend, previous) = sentTrend(sentAt, @base);
        Assert.Equal([1, 1, 0, 0, 1, 0, 0, 1, 0, 0, 1, 1], trend);
        Assert.Equal(1, previous);
    }

    /// <summary>sentTrend of Gasho.Web's home screen: the instructions of the last 24 hours in twelve 2-hour steps, and
    /// those of the 24 hours before.</summary>
    static (int[] Trend, int Previous) sentTrend(List<long> sent, long now)
    {
        const long hour = 3_600_000;
        var trend = new int[12];
        int previous = 0;
        long start = now - 24 * hour;
        foreach (long at in sent)
        {
            if (at >= start && at < now)
            {
                trend[(at - start) / (2 * hour)]++;
            }
            else if (at >= now - 48 * hour && at < start)
            {
                previous++;
            }
        }
        return (trend, previous);
    }

    [Fact]
    public async Task TestCommandsAreCheckedRelayedRecordedAndAnswered()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("0.41.0");
        var session = m(("sessionId", "s1"), ("cwd", "/home/rg/repos/Bobert"), ("title", "整理"), ("status", "idle"), ("managed", true));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        await browser.next("machine");

        // Wrong: answered at once, not relayed.
        await browser.send(m(("type", "session.input"), ("requestId", "a"), ("machine", machine), ("sessionId", "s1"), ("text", "  ")));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "a" && (string?)d(r["result"])["error"] == "入力が空です。", peer.asJSON(r));
        await browser.send(m(("type", "session.input"), ("requestId", "b"), ("machine", "nowhere"), ("sessionId", "s1"), ("text", "x")));
        Assert.Equal("この working server はオフラインです。", d((await browser.next("command.result"))["result"])["error"]);

        // Relayed with a request id of the relay's, recorded in the operations log, and its result goes back.
        await browser.send(m(("type", "session.input"), ("requestId", "c"), ("machine", machine), ("sessionId", "s1"), ("text", "直して"), ("model", "opus")));
        var @event = d((await browser.next("event"))["event"]);
        Assert.True((string?)@event["event"] == "Gasho:session.input" && ((string)@event["summary"]!).StartsWith("直して [model: opus] (by ", StringComparison.Ordinal), peer.asJSON(@event));
        var input = await daemon.next("session.input");
        Assert.True((string?)input["requestId"] != "c" && !input.ContainsKey("machine") && (string?)input["text"] == "直して", peer.asJSON(input));
        await daemon.send(m(("type", "command.result"), ("requestId", input["requestId"]), ("result", m(("ok", true)))));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "c" && (string?)r["machine"] == machine && d(r["result"])["ok"] is true, peer.asJSON(r));

        // The default effort is kept, told to every browser and gasho-daemon, and given to launches.
        await browser.send(m(("type", "defaultEffort.set"), ("requestId", "d"), ("effort", "high")));
        Assert.Equal("high", d((await browser.next("server"))["server"])["defaultEffort"]);
        Assert.Equal("high", (await daemon.next("launch.defaults"))["effort"]);
        r = await browser.next("server.result");
        Assert.True((string?)r["requestId"] == "d" && d(r["result"])["ok"] is true, peer.asJSON(r));
        await browser.send(m(("type", "session.launch"), ("requestId", "e"), ("machine", machine), ("cwd", "/home/rg")));
        var launch = await daemon.next("session.launch");
        Assert.Equal("high", launch["effort"]);
        await daemon.send(m(("type", "command.result"), ("requestId", launch["requestId"]), ("result", m(("ok", true)))));
        await browser.next("command.result");

        // While the Gasho server updates itself, commands wait; listings go on.
        h.Hub.Hold(relay.Updating);
        await browser.send(m(("type", "session.interrupt"), ("requestId", "f"), ("machine", machine), ("sessionId", "s1")));
        Assert.Equal(relay.Updating, d((await browser.next("command.result"))["result"])["error"]);
        h.Hub.Hold("");

        // A hook is kept, and a Stop of a session Gasho started is a notification, which can be read.
        await daemon.send(m(("type", "hook"), ("event", m(("sessionId", "s1"), ("event", "Stop"), ("at", 1000), ("summary", "終わりました")))));
        await browser.next("event");
        var n = d((await browser.next("notification"))["notification"]);
        Assert.True((string?)n["title"] == "整理 の応答が終わりました" && (string?)n["body"] == "終わりました" && n["read"] is false, peer.asJSON(n));
        await browser.send(m(("type", "notification.read"), ("ids", new List<object?> { n["id"] })));
        await browser.next("notification.read");
        Assert.Equal(1L, db.SelectOne<long>(h.App.DB, "SELECT read FROM notifications WHERE id = ?", n["id"]));

        // A command under way when the working server's registration is revoked fails; the machine goes.
        await browser.send(m(("type", "session.interrupt"), ("requestId", "g"), ("machine", machine), ("sessionId", "s1")));
        await daemon.next("session.interrupt");
        h.Hub.DeviceRevoked(machine);
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "g" && (string?)d(r["result"])["error"] == "working server の登録が外されました。", peer.asJSON(r));
        Assert.Equal(machine, (await browser.next("machine.removed"))["id"]);
        Assert.Equal(4001, (await daemon.closed()).Code);
    }

    // A question whose hook ran out (or never reached gasho-daemon) is one Claude Code asks in the terminal: gasho-daemon
    // marks it unanswerable, the browsers are told so, and an answer to it from Gasho is refused, not relayed to go
    // nowhere. A question without the mark is answered as before (4rtofl/Gasho.Hub#102, docs/questions.md).
    [Fact]
    public async Task TestAQuestionThatCanNoLongerBeAnsweredFromGashoIsToldAndItsAnswersAreRefused()
    {
        await using var h = await hubT.start();
        var (machine, daemon, old, cookie) = await h.registered("1.27.2");
        var browser = await h.dial("/ws/client", cookie);
        await browser.next("snapshot");
        await browser.send(m(("type", "features"), ("features", new List<object?> { "machine.sessions" })));
        await browser.send(m(("type", "ping")));
        await browser.next("pong");
        static Dictionary<string, object?> question(object? unanswerable)
        {
            var q = m(("id", "p1"), ("toolName", "AskUserQuestion"), ("input", "{}"), ("at", 1000), ("summary", "どちら？"),
                ("questions", new List<object?> { m(("question", "どちら？"), ("options", new List<object?> { m(("label", "赤")), m(("label", "青")) })) }));
            if (unanswerable is not null)
            {
                q["unanswerable"] = unanswerable;
            }
            return q;
        }
        Task asking(Dictionary<string, object?> q) => daemon.send(m(("type", "sessions"), ("sessions", new List<object?>
        {
            m(("sessionId", "s1"), ("cwd", "/x"), ("status", "waiting"), ("managed", true), ("terminal", "Bobert-s1"), ("permissionRequests", new List<object?> { q })),
        })));
        static object? told(Dictionary<string, object?> m) => d(l(d(l(m["sessions"])[0])["permissionRequests"])[0]).GetValueOrDefault("unanswerable");
        Task answer(string id, string decision) => browser.send(m(("type", "permission.answer"), ("requestId", id), ("machine", machine), ("sessionId", "s1"),
            ("permissionId", "p1"), ("decision", decision), ("answers", new List<object?> { m(("picked", new List<object?> { 0 })) })));

        // Without the mark (an older gasho-daemon), an answer goes to gasho-daemon as before.
        await asking(question(null));
        Assert.Null(told(d((await old.next("machine"))["machine"])));
        await browser.next("machine.sessions");
        await answer("a", "allow");
        await browser.next("event");
        var relayed = await daemon.next("permission.answer");
        await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", true)))));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "a" && d(r["result"])["ok"] is true, peer.asJSON(r));

        // Marked: told as it is, to the browsers that take the whole machine and to those that take what changed.
        await asking(question("expired"));
        Assert.Equal("expired", told(d((await old.next("machine"))["machine"])));
        var changed = await browser.next("machine.sessions");
        Assert.Equal("expired", told(changed));
        // With the name of the session's terminal, for the screen to say how to answer there.
        Assert.Equal("Bobert-s1", d(l(changed["sessions"])[0])["terminal"]);
        // Any answer, a deny too, is refused and not relayed or recorded.
        int i = 0;
        foreach (string decision in (string[])["allow", "always", "deny"])
        {
            string id = "b" + i++;
            await answer(id, decision);
            r = await browser.next("command.result", "event");
            Assert.True((string?)r["type"] == "command.result" && (string?)r["requestId"] == id
                && (string?)d(r["result"])["error"] == "この質問は Gasho から答えられなくなりました。端末で答えてください。", $"{decision}: {peer.asJSON(r)}");
        }

        // A reason this gasho-hub does not know refuses it too; an empty one does not.
        await asking(question("later"));
        await browser.next("machine.sessions");
        await answer("c", "allow");
        Assert.Equal(false, d((await browser.next("command.result"))["result"])["ok"]);
        await asking(question(""));
        await browser.next("machine.sessions");
        await browser.send(m(("type", "permission.answer"), ("requestId", "d"), ("machine", machine), ("sessionId", "s1"),
            ("permissionId", "p1"), ("decision", "deny"), ("message", "やめて")));
        await browser.next("event");
        // The first answer gasho-daemon gets since the one answered before: none of those refused reached it.
        Assert.Equal("やめて", (await daemon.next("permission.answer"))["message"]);
    }

    // The kinds of notification the screens show on their home are the Gasho server's: all until they are changed, told
    // to every browser when one changes them, and kept over a restart (4rtofl/Gasho.Epic#165).
    [Fact]
    public async Task TestTheKindsOfNotificationOnTheHomeAreToldToEveryBrowserAndKept()
    {
        await using var h = await hubT.start();
        var (_, _, pc, cookie) = await h.registered("0.41.0");
        Task<peer> connect() => h.dial("/ws/client", cookie);
        static string kinds(Dictionary<string, object?> m) => peer.asJSON(d(m["server"]).GetValueOrDefault("homeNotificationKinds"));
        static async Task<Dictionary<string, object?>> result(peer p, string requestID)
        {
            var r = await p.next("server.result");
            Assert.Equal(requestID, r["requestId"]);
            return d(r["result"]);
        }
        var phone = await connect();
        Assert.Equal("""["done","permission","idle","error"]""", kinds(await phone.next("snapshot")));

        await pc.send(m(("type", "homeNotificationKinds.set"), ("requestId", "a"), ("kinds", new List<object?> { "error", "permission", "error" })));
        foreach (var p in (peer[])[pc, phone])
        {
            Assert.Equal("""["permission","error"]""", kinds(await p.next("server")));
        }
        Assert.Equal(true, (await result(pc, "a"))["ok"]);

        // A list with something else in it, or no list, changes nothing.
        await pc.send(m(("type", "homeNotificationKinds.set"), ("requestId", "b"), ("kinds", new List<object?> { "done", "plugin" })));
        await pc.send(m(("type", "homeNotificationKinds.set"), ("requestId", "c"), ("kinds", "done")));
        foreach (string id in (string[])["b", "c"])
        {
            Assert.Equal("通知の種類の指定が正しくありません。", (await result(pc, id))["error"]);
        }

        await h.restart();
        Assert.Equal("""["permission","error"]""", kinds(await (await connect()).next("snapshot")));

        // None is kept as none, not taken for never changed.
        var again = await connect();
        await again.next("snapshot");
        await again.send(m(("type", "homeNotificationKinds.set"), ("requestId", "d"), ("kinds", new List<object?>())));
        Assert.Equal("[]", kinds(await again.next("server")));
        Assert.Equal("[]", kinds(await (await connect()).next("snapshot")));
    }

    // The home's button that reads all its notifications at once (4rtofl/Gasho.Epic#342) sends their ids in one
    // notification.read: every browser is told, they are kept read, and the ones it left out (of kinds the home does not
    // show) stay unread.
    [Fact]
    public async Task TestNotificationsReadTogetherAreToldToEveryBrowserAndTheOthersStayUnread()
    {
        await using var h = await hubT.start();
        var (_, daemon, pc, cookie) = await h.registered("1.24.0");
        var sessions = new List<object?>();
        foreach (string id in (string[])["s1", "s2", "s3"])
        {
            sessions.Add(m(("sessionId", id), ("cwd", "/x/" + id), ("title", id), ("status", "idle"), ("managed", true)));
        }
        await daemon.send(m(("type", "sessions"), ("sessions", sessions)));
        await pc.next("machine");
        var phone = await h.dial("/ws/client", cookie);
        await phone.next("snapshot");

        var ids = new Dictionary<string, object?>();
        foreach (var (session, @event) in new (string, string)[] { ("s1", "Stop"), ("s2", "Stop"), ("s3", "StopFailure") })
        {
            await daemon.send(m(("type", "hook"), ("event", m(("sessionId", session), ("event", @event), ("at", 1000), ("summary", "x")))));
            ids[session] = d((await pc.next("notification"))["notification"])["id"];
            await phone.next("notification");
        }

        var read = new List<object?> { ids["s1"], ids["s2"] };
        await pc.send(m(("type", "notification.read"), ("ids", read)));
        foreach (var p in (peer[])[pc, phone])
        {
            Assert.Equal(peer.asJSON(read), peer.asJSON((await p.next("notification.read"))["ids"]));
        }
        var later = await h.dial("/ws/client", cookie);
        var unread = new Dictionary<string, bool>();
        foreach (var n in l((await later.next("snapshot"))["notifications"]))
        {
            unread[(string)d(n)["id"]!] = d(n)["read"] is false;
        }
        Assert.True(!unread[(string)ids["s1"]!] && !unread[(string)ids["s2"]!] && unread[(string)ids["s3"]!] && unread.Count == 3, peer.asJSON(unread));
    }

    [Fact]
    public async Task TestAChatIsLaunchedOnlyByAGashoDaemonThatKnowsItsProfileAndIsMarkedForTheBrowsers()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("1.24.0");
        var differ = await h.dial("/ws/client", cookie);
        await differ.next("snapshot");
        await differ.send(m(("type", "features"), ("features", new List<object?> { "machine.sessions" })));
        await differ.send(m(("type", "ping")));
        await differ.next("pong");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.Equal(requestID, r["requestId"]);
            return d(r["result"]);
        }
        async Task answer(Dictionary<string, object?> launch, string requestID)
        {
            await daemon.send(m(("type", "command.result"), ("requestId", launch["requestId"]), ("result", m(("ok", true)))));
            Assert.Equal(true, (await result(requestID))["ok"]);
        }
        await browser.send(m(("type", "defaultEffort.set"), ("requestId", "d"), ("effort", "high")));
        await browser.next("server");
        await differ.next("server");
        await daemon.next("launch.defaults");
        await browser.next("server.result");
        var chat = m(("type", "session.launch"), ("requestId", "a"), ("machine", machine), ("cwd", "/home/rg/.gasho/chats/c1"), ("profile", "chat"));

        // A gasho-daemon that does not tell its profiles would start an ordinary session: the chat is not relayed.
        await browser.send(chat);
        Assert.Equal("この working server の gasho-daemon は古いため、チャットを起動できません。gasho-daemon を更新してください。", (await result("a"))["error"]);

        // The profiles it tells reach the browsers, those this Gasho server does not know too, each once.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("profiles", new List<object?> { "chat", "later", 3, "", "chat" })));
        Assert.Equal("""["chat","later"]""", peer.asJSON(d((await browser.next("machine"))["machine"])["profiles"]));
        await differ.next("machine");

        // A profile that is not one is refused before anything else.
        (chat["requestId"], chat["profile"]) = ("b", "later");
        await browser.send(chat);
        Assert.Equal("起動の設定の指定が正しくありません。", (await result("b"))["error"]);

        // A chat goes to gasho-daemon with its profile and, as every launch does, the default effort; the audit log names it.
        (chat["requestId"], chat["profile"]) = ("c", "chat");
        await browser.send(chat);
        var e = d((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("/home/rg/.gasho/chats/c1 [profile: chat] [effort: high] (by ", StringComparison.Ordinal), peer.asJSON(e));
        await differ.next("event");
        var launch = await daemon.next("session.launch");
        Assert.True((string?)launch["profile"] == "chat" && (string?)launch["effort"] == "high" && (string?)launch["cwd"] == "/home/rg/.gasho/chats/c1", peer.asJSON(launch));
        await answer(launch, "c");

        // What the browser chose is kept.
        (chat["requestId"], chat["effort"], chat["model"]) = ("d", "low", "sonnet");
        await browser.send(chat);
        await browser.next("event");
        await differ.next("event");
        launch = await daemon.next("session.launch");
        Assert.True((string?)launch["profile"] == "chat" && (string?)launch["effort"] == "low" && (string?)launch["model"] == "sonnet", $"chosen: {peer.asJSON(launch)}");
        await answer(launch, "d");

        // A launch without a profile goes as it did.
        await browser.send(m(("type", "session.launch"), ("requestId", "e"), ("machine", machine), ("cwd", "/home/rg")));
        await browser.next("event");
        await differ.next("event");
        launch = await daemon.next("session.launch");
        Assert.True(!launch.ContainsKey("profile") && (string?)launch["effort"] == "high", $"ordinary: {peer.asJSON(launch)}");
        await answer(launch, "e");

        // The mark gasho-daemon puts on a chat's session reaches every browser, in the whole machine and in a diff.
        var chatSession = m(("sessionId", "s1"), ("cwd", "/home/rg/.gasho/chats/c1"), ("status", "idle"), ("managed", true), ("profile", "chat"));
        var ordinary = m(("sessionId", "s2"), ("cwd", "/home/rg"), ("status", "idle"), ("managed", true));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { chatSession, ordinary })));
        var sessions = l(d((await browser.next("machine"))["machine"])["sessions"]);
        Assert.True(sessions.Count == 2 && (string?)d(sessions[0])["profile"] == "chat" && !d(sessions[1]).ContainsKey("profile"), $"machine: {peer.asJSON(sessions)}");
        var changed = l((await differ.next("machine.sessions"))["sessions"]);
        Assert.True(changed.Count == 2 && (string?)d(changed[0])["profile"] == "chat" && !d(changed[1]).ContainsKey("profile"), $"machine.sessions: {peer.asJSON(changed)}");
    }

    // A plugin's useResumeSession (plugin API 1.24, 4rtofl/Gasho.Epic#209) sends session.resume and session.wake as Gasho's own
    // screens do: the browser lets only a plugin with the permission session.launch send them, and gasho-hub relays them alike.
    [Fact]
    public async Task TestASessionIsResumedAndWokenThroughTheRelay()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.Equal(requestID, r["requestId"]);
            return d(r["result"]);
        }

        // A gasho-daemon that does not say it can resume is not sent session.resume.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true)));
        await browser.next("machine");
        await browser.send(m(("type", "session.resume"), ("requestId", "a"), ("machine", machine), ("sessionId", "old")));
        Assert.Equal("この working server の gasho-daemon は古いため、過去の会話を一覧にも開き直しもできません。gasho-daemon を更新してください。", (await result("a"))["error"]);

        // session.resume reaches gasho-daemon, and the session it opened again comes back to the browser.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canResume", true)));
        await browser.next("machine");
        await browser.send(m(("type", "session.resume"), ("requestId", "b"), ("machine", machine), ("sessionId", "old")));
        var e = d((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("old (by ", StringComparison.Ordinal), peer.asJSON(e));
        var resume = await daemon.next("session.resume");
        Assert.Equal("old", resume["sessionId"]);
        await daemon.send(m(("type", "command.result"), ("requestId", resume["requestId"]), ("result", m(("ok", true), ("sessionId", "new")))));
        var r = await result("b");
        Assert.True(r["ok"] is true && (string?)r["sessionId"] == "new", peer.asJSON(r));

        // A failure comes back as gasho-daemon says it.
        await browser.send(m(("type", "session.resume"), ("requestId", "c"), ("machine", machine), ("sessionId", "gone")));
        await browser.next("event");
        resume = await daemon.next("session.resume");
        await daemon.send(m(("type", "command.result"), ("requestId", resume["requestId"]), ("result", m(("ok", false), ("error", "会話が見つかりません。")))));
        r = await result("c");
        Assert.True(r["ok"] is false && (string?)r["error"] == "会話が見つかりません。", peer.asJSON(r));

        // session.wake reaches gasho-daemon too.
        await browser.send(m(("type", "session.wake"), ("requestId", "d"), ("machine", machine), ("sessionId", "new")));
        await browser.next("event");
        var wake = await daemon.next("session.wake");
        Assert.Equal("new", wake["sessionId"]);
        await daemon.send(m(("type", "command.result"), ("requestId", wake["requestId"]), ("result", m(("ok", true)))));
        Assert.Equal(true, (await result("d"))["ok"]);
    }

    // Fast (4rtofl/Gasho.Epic#780, 4rtofl/Gasho.Hub#202): a working server that can switches it is told so in its features
    // and Claude Code's operations, a session's fast reaches the screens, an input with fast is sent only to a gasho-daemon
    // that can, and it is written in the record's summary with Ultracode.
    [Fact]
    public async Task TestFastIsToldRelayedAndRecordedOnlyForAGashoDaemonThatCan()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.11.0");
        var claude = m(("status", "available"), ("canLaunch", true), ("operations", new List<object?> { "model", "effort", "ultracode" }));
        await daemon.send(m(("type", "capabilities"), ("features", new List<object?> { "model", "effort", "ultracode" }), ("agents", m(("claude", claude)))));
        await browser.next("machine");
        var session = m(("sessionId", "c1"), ("cwd", "/home/rg"), ("status", "idle"), ("managed", true), ("fast", true));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        Assert.Equal(true, d(l(d((await browser.next("machine"))["machine"])["sessions"])[0])["fast"]);
        var input = m(("type", "session.input"), ("requestId", "a"), ("machine", machine), ("sessionId", "c1"), ("text", "直して"), ("fast", true));
        await browser.send(input);
        Assert.Equal("この working server の gasho-daemon は古いため、次のものを扱えません：Fast。gasho-daemon を更新してください。", d((await browser.next("command.result"))["result"])["error"]);

        claude["operations"] = new List<object?> { "model", "effort", "ultracode", "fast" };
        await daemon.send(m(("type", "capabilities"), ("features", new List<object?> { "model", "effort", "ultracode", "fast" }), ("agents", m(("claude", claude)))));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.Equal("""["model","effort","ultracode","fast"]""", peer.asJSON(mm["features"]));
        Assert.Equal("""["model","effort","ultracode","fast"]""", peer.asJSON(d(d(mm["agents"])["claude"])["operations"]));
        (input["requestId"], input["ultracode"]) = ("b", false);
        await browser.send(input);
        var e = d((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("直して [ultracode: off] [fast: on] (by ", StringComparison.Ordinal), peer.asJSON(e));
        var got = await daemon.next("session.input");
        Assert.True(got["fast"] is true && got["ultracode"] is false && (string?)got["text"] == "直して", peer.asJSON(got));
        (input["requestId"], input["fast"]) = ("c", "on");
        await browser.send(input);
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "c" && (string?)d(r["result"])["error"] == "Fast の指定が正しくありません。", peer.asJSON(r));
        (input["requestId"], input["fast"], input["text"]) = ("d", false, "/fast on");
        await browser.send(input);
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "d" && ((string)d(r["result"])["error"]!).StartsWith("Fast は、入力欄のツールのボタンで切り替えてください。", StringComparison.Ordinal), peer.asJSON(r));
    }

    [Fact]
    public async Task TestAModelOfAnAgentsListIsSentOnlyToAGashoDaemonThatListsThem()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.11.0");
        var session = m(("sessionId", "c1"), ("cwd", "/home/rg"), ("status", "idle"), ("managed", true), ("agent", "codex"));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        await browser.next("machine");
        var codex = m(("status", "available"), ("canLaunch", true), ("operations", new List<object?>()));
        await daemon.send(m(("type", "capabilities"), ("features", new List<object?> { "model", "effort" }), ("agents", m(("codex", codex)))));
        await browser.next("machine");
        var input = m(("type", "session.input"), ("requestId", "a"), ("machine", machine), ("sessionId", "c1"), ("text", "直して"), ("agentModel", "gpt-6-luna"));
        await browser.send(input);
        Assert.Equal("この working server の gasho-daemon は古いため、次のものを扱えません：モデル。gasho-daemon を更新してください。", d((await browser.next("command.result"))["result"])["error"]);

        codex["operations"] = new List<object?> { "model", "effort" };
        codex["models"] = new List<object?>
        {
            m(("id", "gpt-6-luna"), ("name", "GPT-6-Luna"), ("efforts", new List<object?> { "low", "High!", "high", "low" }), ("defaultEffort", "low")),
            m(("id", "no id"), ("name", "X"), ("efforts", new List<object?>())),
        };
        await daemon.send(m(("type", "capabilities"), ("features", new List<object?> { "model", "effort" }), ("agents", m(("codex", codex)))));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.Equal("""[{"defaultEffort":"low","efforts":["low","high"],"id":"gpt-6-luna","name":"GPT-6-Luna"}]""", peer.asJSON(d(d(mm["agents"])["codex"])["models"]));
        (input["requestId"], input["agentEffort"]) = ("b", "high");
        await browser.send(input);
        var e = d((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("直して [model: gpt-6-luna] [effort: high] (by ", StringComparison.Ordinal), peer.asJSON(e));
        var got = await daemon.next("session.input");
        Assert.True((string?)got["agentModel"] == "gpt-6-luna" && (string?)got["agentEffort"] == "high", peer.asJSON(got));
        (input["requestId"], input["agentEffort"]) = ("c", "High!");
        await browser.send(input);
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "c" && (string?)d(r["result"])["error"] == "Effort の指定が正しくありません。", peer.asJSON(r));
    }

    // Qwen Code (4rtofl/Gasho.Epic#793) is launched as Antigravity is: only on a gasho-daemon that says it can, with its
    // thinking off ("none") if asked, and with no account; its defaults are kept as Antigravity's are.
    [Fact]
    public async Task TestAQwenCodeSessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.24.0");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.True((string?)r["requestId"] == requestID, $"command.result: {peer.asJSON(r)}");
            return d(r["result"]);
        }
        var launch = m(("type", "session.launch"), ("requestId", "a"), ("machine", machine), ("cwd", "/home/rg"), ("agent", "qwen"), ("effort", "none"));

        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("agents", m(("claude", m(("status", "available"), ("canLaunch", true)))))));
        await browser.next("machine");
        await browser.send(launch);
        var told = await result("a");
        Assert.True((string?)told["error"] == "この working server では Qwen Code を使えません。Qwen Code を入れ、Beta 機能「Qwen Code」を On にして、gasho-daemon を更新してください。", $"not told: {peer.asJSON(told)}");

        var qwen = m(("status", "loginRequired"), ("version", "0.30.0"), ("canLaunch", true), ("operations", new List<object?> { "effort", "files", "skills" }));
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("agents", m(("qwen", qwen)))));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.Equal("""{"qwen":{"canLaunch":true,"operations":["effort","files","skills"],"status":"loginRequired","version":"0.30.0"}}""", peer.asJSON(mm["agents"]));
        launch["requestId"] = "b";
        await browser.send(launch);
        await browser.next("event");
        var got = await daemon.next("session.launch");
        Assert.True((string?)got["agent"] == "qwen" && (string?)got["effort"] == "none" && got.GetValueOrDefault("model") is null, $"relayed: {peer.asJSON(got)}");

        // "none" is Qwen Code's alone; and Qwen Code has no accounts.
        await browser.send(m(("type", "session.launch"), ("requestId", "c"), ("machine", machine), ("cwd", "/home/rg"), ("effort", "none")));
        var r = await result("c");
        Assert.True((string?)r["error"] == "Effort の指定が正しくありません。", $"claude none: {peer.asJSON(r)}");
        (launch["requestId"], launch["account"]) = ("d", "home");
        await browser.send(launch);
        r = await result("d");
        Assert.True((string?)r["error"] == "Qwen Code のセッションでは、アカウントを選べません。", $"account: {peer.asJSON(r)}");

        await browser.send(m(("type", "agentDefault.set"), ("requestId", "e"), ("agent", "qwen"), ("field", "effort"), ("value", "none")));
        await browser.next("server.result");
        var defaults = await daemon.next("agent.defaults");
        Assert.True(peer.asJSON(defaults["defaults"]) == """{"qwen":{"effort":"none"}}""", $"defaults: {peer.asJSON(defaults)}");
    }

    // Antigravity (4rtofl/Gasho.Epic#79) is launched as Codex is: only on a gasho-daemon that says it can, since an older one
    // would launch Claude Code in its place, and without Claude Code's defaults, which are not its own.
    [Fact]
    public async Task TestAnAntigravitySessionIsLaunchedOnlyOnAGashoDaemonThatKnowsIt()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("1.24.0");
        async Task<Dictionary<string, object?>> result(string requestID)
        {
            var r = await browser.next("command.result");
            Assert.Equal(requestID, r["requestId"]);
            return d(r["result"]);
        }
        foreach (var (id, msg) in new Dictionary<string, Dictionary<string, object?>> { ["a"] = m(("type", "defaultModel.set"), ("model", "opus")), ["b"] = m(("type", "defaultEffort.set"), ("effort", "high")) })
        {
            msg["requestId"] = id;
            await browser.send(msg);
            await browser.next("server.result");
            await daemon.next("launch.defaults");
        }
        var launch = m(("type", "session.launch"), ("requestId", "c"), ("machine", machine), ("cwd", "/home/rg"), ("agent", "antigravity"));

        // A gasho-daemon that does not tell Antigravity: agy is not installed, or gasho-daemon does not know it.
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("agents", m(("claude", m(("status", "available"), ("canLaunch", true)))))));
        await browser.next("machine");
        await browser.send(launch);
        Assert.Equal("この working server では Antigravity を使えません。agy を入れて、gasho-daemon を更新してください。", (await result("c"))["error"]);
        // One that tells it but does not launch it.
        var antigravity = m(("status", "available"), ("version", "1.5.26"), ("operations", new List<object?> { "effort", "files", "skills" }));
        var agents = m(("antigravity", antigravity));
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("agents", agents)));
        await browser.next("machine");
        launch["requestId"] = "d";
        await browser.send(launch);
        Assert.Equal("この working server の gasho-daemon は古いため、Antigravity のセッションを起動できません。gasho-daemon を更新してください。", (await result("d"))["error"]);

        // One that launches it is sent the launch as the browser asked, without Claude Code's default model and effort.
        antigravity["canLaunch"] = true;
        // "chat" says it launches Antigravity as a chat too (4rtofl/Gasho.Epic#649): the screen is told it as it is.
        antigravity["operations"] = new List<object?> { "model", "effort", "files", "skills", "fork", "chat" };
        antigravity["models"] = new List<object?>
        {
            m(("id", "gemini-4-neon"), ("name", "Gemini 4 Neon"), ("efforts", new List<object?> { "low", "medium", "high", "xhigh" }), ("defaultEffort", "high")),
            m(("id", "gemini-pro-orchestrator"), ("name", "Gemini Pro Orchestrator"), ("efforts", new List<object?>())),
        };
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("agents", agents)));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.Equal("""{"antigravity":{"canLaunch":true,"models":[{"defaultEffort":"high","efforts":["low","medium","high","xhigh"],"id":"gemini-4-neon","name":"Gemini 4 Neon"},{"efforts":[],"id":"gemini-pro-orchestrator","name":"Gemini Pro Orchestrator"}],"operations":["model","effort","files","skills","fork","chat"],"status":"available","version":"1.5.26"}}""",
            peer.asJSON(mm["agents"]));
        launch["requestId"] = "e";
        await browser.send(launch);
        var e = d((await browser.next("event"))["event"]);
        Assert.True(((string)e["summary"]!).StartsWith("/home/rg [antigravity] (by ", StringComparison.Ordinal), peer.asJSON(e));
        var got = await daemon.next("session.launch");
        Assert.True((string?)got["agent"] == "antigravity" && !got.ContainsKey("model") && !got.ContainsKey("effort") && (string?)got["cwd"] == "/home/rg", peer.asJSON(got));
        await daemon.send(m(("type", "command.result"), ("requestId", got["requestId"]), ("result", m(("ok", true), ("sessionId", "a1")))));
        var r = await result("e");
        Assert.True(r["ok"] is true && (string?)r["sessionId"] == "a1", peer.asJSON(r));

        // An input to its session switches the model and the thinking level of the agent's own list.
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?>
        {
            m(("sessionId", "a1"), ("cwd", "/home/rg"), ("status", "idle"), ("managed", true), ("agent", "antigravity"), ("model", "gemini-4-neon"), ("agentEffort", "high")),
        })));
        await browser.next("machine");
        await browser.send(m(("type", "session.input"), ("requestId", "f"), ("machine", machine), ("sessionId", "a1"), ("text", "直して"), ("agentModel", "gemini-pro-orchestrator"), ("agentEffort", "low")));
        await browser.next("event");
        got = await daemon.next("session.input");
        Assert.True((string?)got["agentModel"] == "gemini-pro-orchestrator" && (string?)got["agentEffort"] == "low", $"input: {peer.asJSON(got)}");

        // Claude Code's launches still start with its defaults.
        await browser.send(m(("type", "session.launch"), ("requestId", "g"), ("machine", machine), ("cwd", "/home/rg"), ("agent", "claude")));
        await browser.next("event");
        got = await daemon.next("session.launch");
        Assert.True((string?)got["model"] == "opus" && (string?)got["effort"] == "high", $"claude: {peer.asJSON(got)}");

        // Antigravity can be the default agent, which is kept for every browser.
        await browser.send(m(("type", "defaultAgent.set"), ("requestId", "h"), ("agent", "antigravity")));
        Assert.Equal("antigravity", d((await browser.next("server"))["server"])["defaultAgent"]);
        await browser.next("server.result");
        var other = await h.dial("/ws/client", cookie);
        Assert.Equal("antigravity", d((await other.next("snapshot"))["server"])["defaultAgent"]);
        await browser.send(m(("type", "defaultAgent.set"), ("requestId", "i"), ("agent", "gemini")));
        Assert.Equal("エージェントの指定が正しくありません。", d((await browser.next("server.result"))["result"])["error"]);

        // Its default model and thinking level are kept apart from Claude Code's and Codex's, as any the agent may name
        // (which ones it offers differs between working servers), and told to gasho-daemon in agent.defaults.
        foreach (var (id, msg) in new Dictionary<string, Dictionary<string, object?>> { ["j"] = m(("field", "model"), ("value", "gemini-pro-orchestrator")), ["k"] = m(("field", "effort"), ("value", "xhigh")) })
        {
            (msg["type"], msg["requestId"], msg["agent"]) = ("agentDefault.set", id, "antigravity");
            await browser.send(msg);
            await browser.next("server");
            r = await browser.next("server.result");
            Assert.True((string?)r["requestId"] == id && d(r["result"])["ok"] is true, $"agentDefault.set {peer.asJSON(msg)}: {peer.asJSON(r)}");
            await daemon.next("agent.defaults");
        }
        await browser.send(m(("type", "agentDefault.set"), ("requestId", "l"), ("agent", "antigravity"), ("field", "effort"), ("value", "X high")));
        Assert.Equal("Effort の指定が正しくありません。", d((await browser.next("server.result"))["result"])["error"]);
        var again = await h.dial("/ws/client", cookie);
        var server = d((await again.next("snapshot"))["server"]);
        Assert.True(peer.asJSON(server["agentDefaults"]) == """{"antigravity":{"effort":"xhigh","model":"gemini-pro-orchestrator"}}"""
            && (string?)server["defaultModel"] == "opus" && (string?)server["defaultEffort"] == "high", $"read again: {peer.asJSON(server)}");
        // A gasho-daemon that connects is told them, besides Claude Code's in launch.defaults.
        var (mac, token) = h.machine("mac");
        var connecting = await h.dial("/ws/daemon");
        await connecting.send(m(("type", "hello"), ("machineId", mac), ("token", token), ("daemonVersion", "1.24.0")));
        await connecting.next("welcome");
        var defaults = await connecting.next("launch.defaults");
        Assert.True((string?)defaults["model"] == "opus" && (string?)defaults["effort"] == "high", peer.asJSON(defaults));
        Assert.Equal("""{"antigravity":{"effort":"xhigh","model":"gemini-pro-orchestrator"}}""", peer.asJSON((await connecting.next("agent.defaults"))["defaults"]));
    }

    [Fact]
    public async Task TestCodexDefaultsAreKeptApartFromClaudeCodesAndToldInAMessageOfTheirOwn()
    {
        await using var h = await hubT.start();
        var (_, daemon, browser, _) = await h.registered("1.11.0");
        async Task<Dictionary<string, object?>> set(string id, Dictionary<string, object?> msg)
        {
            (msg["type"], msg["requestId"]) = ("agentDefault.set", id);
            await browser.send(msg);
            return d((await browser.next("server.result"))["result"]);
        }
        await browser.send(m(("type", "defaultModel.set"), ("requestId", "a"), ("model", "opus")));
        await browser.next("server.result");

        Assert.Equal(true, (await set("b", m(("agent", "codex"), ("field", "model"), ("value", "gpt-5.6-luna"))))["ok"]);
        Assert.Equal("""{"codex":{"model":"gpt-5.6-luna"}}""", peer.asJSON((await daemon.next("agent.defaults"))["defaults"]));
        // Every browser is told before the one that asked hears it was done.
        await browser.send(m(("type", "agentDefault.set"), ("requestId", "c"), ("agent", "codex"), ("field", "effort"), ("value", "low")));
        var server = d((await browser.next("server"))["server"]);
        Assert.True((string?)server["defaultModel"] == "opus" && peer.asJSON(server["agentDefaults"]) == """{"codex":{"effort":"low","model":"gpt-5.6-luna"}}""", peer.asJSON(server));
        var r = await browser.next("server.result");
        Assert.True((string?)r["requestId"] == "c" && d(r["result"])["ok"] is true, peer.asJSON(r));
        await daemon.next("agent.defaults");
        foreach (var (error, msg) in new Dictionary<string, Dictionary<string, object?>>
        {
            ["エージェントの指定が正しくありません。"] = m(("agent", "claude"), ("field", "model"), ("value", "opus")),
            ["既定の項目の指定が正しくありません。"] = m(("agent", "codex"), ("field", "ultracode"), ("value", "on")),
            ["Effort の指定が正しくありません。"] = m(("agent", "codex"), ("field", "effort"), ("value", "High!")),
        })
        {
            Assert.Equal(error, (await set("d", msg))["error"]);
        }

        // A gasho-daemon that connects gets Claude Code's in launch.defaults as before (an older one reads nothing else
        // there), and Codex's in agent.defaults.
        var (mac, token) = h.machine("mac");
        var other = await h.dial("/ws/daemon");
        await other.send(m(("type", "hello"), ("machineId", mac), ("token", token), ("daemonVersion", "1.11.0")));
        await other.next("welcome");
        Assert.Equal("""{"model":"opus","type":"launch.defaults"}""", peer.asJSON(await other.next("launch.defaults")));
        Assert.Equal("""{"codex":{"effort":"low","model":"gpt-5.6-luna"}}""", peer.asJSON((await other.next("agent.defaults"))["defaults"]));

        // Without a value: the agent's own default.
        await set("e", m(("agent", "codex"), ("field", "model")));
        Assert.Equal("""{"codex":{"effort":"low"}}""", peer.asJSON((await daemon.next("agent.defaults"))["defaults"]));
    }

    [Fact]
    public async Task TestWhatWorkingServersTellReachesTheBrowsers()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("0.41.0");
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canReadUsage", true), ("canEnd", "yes"),
            ("features", new List<object?> { "model", "nope" }), ("models", new List<object?> { m(("id", "opus"), ("name", "Opus")), m(("id", "x"), ("name", "X")) })));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.True(mm["canLaunch"] is true && mm["canReadUsage"] is true && !mm.ContainsKey("canEnd") && l(mm["features"]).Count == 1 && l(mm["models"]).Count == 1,
            $"capabilities: {peer.asJSON(mm)}");
        await daemon.send(m(("type", "memory"), ("memory", m(("total", 8), ("used", 3)))));
        var got = await browser.next("machine.memory");
        Assert.True((string?)got["machine"] == machine && d(got["memory"])["used"] is 3.0, peer.asJSON(got));

        // The plan usage is read when asked for, once.
        await browser.send(m(("type", "usage.get"), ("machine", machine), ("maxAgeMs", 0)));
        Assert.Equal(true, d((await browser.next("machine.usage"))["usage"])["reading"]);
        await daemon.next("usage.get");
        await daemon.send(m(("type", "usage"), ("error", "読めません")));
        var u = d((await browser.next("machine.usage"))["usage"]);
        Assert.True((string?)u["error"] == "読めません" && !u.ContainsKey("reading"), peer.asJSON(u));

        await daemon.send(m(("type", "token.days"), ("days", new List<object?> { new List<object?> { DateTime.Now.ToString("yyyy-MM-dd"), 42 }, new List<object?> { "x", 1 } })));
        Assert.Single(l((await browser.next("token.days.update"))["days"]));
        await browser.send(m(("type", "token.days.get")));
        var days = await browser.next("token.days");
        Assert.True(days["reported"] is true && l(d(days["days"])[machine]).Count == 1, peer.asJSON(days));

        // A worktree named by its working server is told to every browser, and kept.
        await daemon.send(m(("type", "worktree.name"), ("requestId", "w"), ("path", "/home/rg/wt"), ("name", " 修正 ")));
        var r = await daemon.next("worktree.name.result");
        Assert.True((string?)r["requestId"] == "w" && d(r["result"])["ok"] is true, peer.asJSON(r));
        Assert.Equal("修正", d(d((await browser.next("machine"))["machine"])["worktreeNames"])["/home/rg/wt"]);

        // A browser that connects later is given all of it; once the working server goes, its memory is forgotten.
        var later = await h.dial("/ws/client", cookie);
        var snapshot = await later.next("snapshot");
        Assert.True(d(snapshot["memory"]).Count == 1 && d(snapshot["usage"]).Count == 1 && l(snapshot["machines"]).Count == 1, $"snapshot: {peer.asJSON(snapshot)}");
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        Assert.Equal(false, d((await browser.next("machine"))["machine"])["connected"]);
        Assert.False((await browser.next("machine.memory")).ContainsKey("memory"), "memory forgotten");
    }

    // While hub.db cannot be written, what the relay keeps is lost and all else goes on; browsers are told that the writes
    // fail, and that they work again (4rtofl/Gasho.Epic#40).
    [Fact]
    public async Task TestTheRelayGoesOnWhileHubDbCannotBeWritten()
    {
        var pushed = System.Threading.Channels.Channel.CreateBounded<Dictionary<string, object?>>(1);
        await using var h = await hubT.start(new relay.Sources
        {
            Update = _ => m(("ok", true)),
            Notify = (n, _, _, _) => pushed.Writer.TryWrite(n),
        });
        var (machine, token) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");
        h.failWrites(true);

        // A browser that connects meanwhile is given its snapshot, and hears of all that follows.
        var browser = await h.dial("/ws/client", cookie);
        var failed = d((await browser.next("snapshot"))["server"]).GetValueOrDefault("dbWriteFailed") as Dictionary<string, object?>;
        Assert.True(failed?.GetValueOrDefault("error") is string e && e.Contains("database or disk is full", StringComparison.Ordinal)
            && failed["since"] is not null && failed["at"] is not null, $"dbWriteFailed: {peer.asJSON(failed)}");
        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "1.7.0")));
        await daemon.next("welcome");
        Assert.Equal(true, d((await browser.next("machine"))["machine"])["connected"]);
        var session = m(("sessionId", "s1"), ("cwd", "/x"), ("title", "整理"), ("status", "idle"), ("managed", true));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        Assert.Single(l(d((await browser.next("machine"))["machine"])["sessions"]));
        await daemon.send(m(("type", "token.days"), ("days", new List<object?> { new List<object?> { DateTime.Now.ToString("yyyy-MM-dd"), 42 } })));
        await browser.next("token.days.update");

        // A hook, its notification and Web Push.
        await daemon.send(m(("type", "hook"), ("event", m(("sessionId", "s1"), ("event", "Stop"), ("at", 1000), ("summary", "終わりました")))));
        await browser.next("event");
        var n = d((await browser.next("notification"))["notification"]);
        using (var cts = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken))
        {
            cts.CancelAfter(TimeSpan.FromSeconds(5));
            Dictionary<string, object?> p;
            try
            {
                p = await pushed.Reader.ReadAsync(cts.Token);
            }
            catch (OperationCanceledException)
            {
                Assert.Fail("no web push");
                return;
            }
            Assert.Equal(n["id"], p["id"]);
        }
        // Marking what was not kept as read changes nothing, which tells nothing of the writes: browsers are not told they work.
        await browser.send(m(("type", "notification.read"), ("ids", new List<object?> { n["id"] })));
        Assert.Equal("notification.read", (await browser.next("notification.read", "server"))["type"]);

        // Commands are relayed and answered, as is an update of the Gasho server.
        await browser.send(m(("type", "session.input"), ("requestId", "c"), ("machine", machine), ("sessionId", "s1"), ("text", "直して")));
        await browser.next("event");
        var input = await daemon.next("session.input");
        await daemon.send(m(("type", "command.result"), ("requestId", input["requestId"]), ("result", m(("ok", true)))));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "c" && d(r["result"])["ok"] is true, peer.asJSON(r));
        await browser.send(m(("type", "hub.update"), ("requestId", "u"), ("version", "9.9.9")));
        r = await browser.next("server.result");
        Assert.True((string?)r["requestId"] == "u" && d(r["result"])["ok"] is true, peer.asJSON(r));

        // A working server that goes is told of, and a request waiting for it is answered at once.
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 5)));
        await daemon.next("transcript.get");
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        Assert.Equal(false, d((await browser.next("machine"))["machine"])["connected"]);
        Assert.Equal("working server との接続が切れました。", (await browser.next("transcript.page"))["error"]);
        Assert.Equal(0L, db.SelectOne<long>(h.App.DB, "SELECT (SELECT count(*) FROM events) + (SELECT count(*) FROM notifications)"));

        // A write of one table that works (another page connects: devices) does not end the failures of the others.
        h.failWrites(false);
        await h.dial("/ws/client", cookie);
        await browser.notSent("server");
        // Once each table that failed is written again, browsers hear that it is over.
        daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "1.7.0")));
        await daemon.next("welcome");
        await daemon.send(m(("type", "token.days"), ("days", new List<object?> { new List<object?> { DateTime.Now.ToString("yyyy-MM-dd"), 43 } })));
        await browser.next("token.days.update");
        await browser.notSent("server");
        await daemon.send(m(("type", "hook"), ("event", m(("sessionId", "s1"), ("event", "Stop"), ("at", 2000), ("summary", "終わりました")))));
        Assert.False(d((await browser.next("server"))["server"]).ContainsKey("dbWriteFailed"));
    }

    // A session or an entry of a conversation without the fields a browser reads of each would stop it drawing the
    // sidebar or the conversation (4rtofl/Gasho.Epic#46): it is left out, the others reach the browsers as they came.
    [Fact]
    public async Task TestSessionsAndEntriesWithoutTheirFieldsAreLeftOut()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("0.41.0");
        var good = m(("sessionId", "s1"), ("cwd", "/w/a"), ("status", "idle"), ("worktree", m(("path", "/w/a"), ("repo", "/w/main"), ("branch", "fix"))));
        var noRepo = m(("sessionId", "s2"), ("cwd", "/w/b"), ("status", "idle"), ("worktree", m(("path", "/w/b"))));
        var noCwd = m(("sessionId", "s3"), ("status", "idle"));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { good, noRepo, noCwd })));
        var sessions = l(d((await browser.next("machine"))["machine"])["sessions"]);
        Assert.True(sessions.Count == 1 && (string?)d(sessions[0])["sessionId"] == "s1", peer.asJSON(sessions));
        string kept = db.SelectOne<string>(h.App.DB, "SELECT sessions FROM machines WHERE id = ?", machine);
        Assert.True(!kept.Contains("s2", StringComparison.Ordinal) && kept.Contains("s1", StringComparison.Ordinal), kept);

        var said = m(("uuid", "u1"), ("role", "assistant"), ("blocks", new List<object?> { m(("type", "text"), ("text", "<b>済み</b>")) }));
        // Where a Stop hook kept Claude going (session-paging): an entry with no blocks, which goes as it came.
        var stopped = m(("uuid", "h1"), ("role", "system"), ("blocks", new List<object?>()), ("stopBlocked", true));
        var broken = new List<object?>
        {
            m(("uuid", "u2"), ("role", "assistant")),
            m(("uuid", "u3"), ("role", "user"), ("blocks", new List<object?> { m(("text", "型がない")) })),
            m(("uuid", "u4"), ("role", "user"), ("blocks", new List<object?> { m(("type", "text")) })),
            "u5",
        };
        await daemon.send(m(("type", "transcript.append"), ("sessionId", "s1"), ("entries", new List<object?> { said, stopped }.Concat(broken).ToList())));
        var got = l((await browser.next("transcript.append"))["entries"]);
        Assert.True(got.Count == 2 && (string?)d(got[0])["uuid"] == "u1" && d(got[1])["stopBlocked"] is true, $"transcript.append: {peer.asJSON(got)}");
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 50)));
        var get = await daemon.next("transcript.get");
        await daemon.send(m(("type", "transcript.page"), ("requestId", get["requestId"]), ("sessionId", "s1"), ("entries", broken.Concat([said, stopped]).ToList()), ("start", 0), ("total", 6)));
        got = l((await browser.next("transcript.page"))["entries"]);
        Assert.True(got.Count == 2 && (string?)d(l(d(got[0])["blocks"])[0])["text"] == "<b>済み</b>" && d(got[1])["stopBlocked"] is true, $"transcript.page: {peer.asJSON(got)}");

        // What an earlier gasho-hub kept is not told once it restarts, while the working server is offline.
        store.SaveMachine(h.App.DB, m(("id", machine), ("lastSeen", 1), ("sessions", new List<object?> { good, noRepo })));
        await h.restart();
        var later = await h.dial("/ws/client", cookie);
        var mm = d(l((await later.next("snapshot"))["machines"])[0]);
        sessions = l(mm["sessions"]);
        Assert.True(mm["connected"] is false && sessions.Count == 1 && (string?)d(sessions[0])["sessionId"] == "s1", $"restarted: {peer.asJSON(mm)}");
    }

    [Fact]
    public async Task TestBrowsersThatTakeThemAreToldOnlyTheSessionsThatChanged()
    {
        await using var h = await hubT.start();
        var (machine, daemon, whole, cookie) = await h.registered("1.10.0");
        var browser = await h.dial("/ws/client", cookie);
        Assert.Equal(0.0, d(l((await browser.next("snapshot"))["machines"])[0])["sessionsSeq"]);
        await browser.send(m(("type", "features"), ("features", new List<object?> { "machine.sessions", "later" })));
        await browser.send(m(("type", "ping")));
        await browser.next("pong");
        string kept() => db.SelectOne<string>(h.App.DB, "SELECT sessions FROM machines WHERE id = ?", machine);
        static Dictionary<string, object?> session(string id, string status, int tokens) =>
            m(("sessionId", id), ("cwd", "/x"), ("status", status), ("tokens", m(("input", tokens))), ("tokenHours", new List<object?> { new List<object?> { 0, m(("input", tokens)) } }));
        async Task diff(double seq, string[] ids, string[] sessions)
        {
            var got = await browser.next("machine.sessions");
            var told = l(got["sessions"]).Select(peer.asJSON).ToList();
            var gotIDs = l(got["ids"]);
            Assert.True((string?)got["machine"] == machine && got["seq"] is double s && s == seq && gotIDs.Count == ids.Length && told.Count == sessions.Length,
                $"machine.sessions: {peer.asJSON(got)}, want {seq} [{string.Join(",", ids)}] [{string.Join(",", sessions)}]");
            Assert.Equal(ids, gotIDs.Select(id => (string)id!).ToArray());
            for (int i = 0; i < sessions.Length; i++)
            {
                Assert.True(told[i].Contains(sessions[i], StringComparison.Ordinal), $"sessions: {string.Join(",", told)}, want {string.Join(",", sessions)}");
            }
            // The other browser gets the whole machine, as it did.
            var mm = d((await whole.next("machine"))["machine"]);
            Assert.True(mm["sessionsSeq"] is double ss && ss == seq && l(mm["sessions"]).Count == ids.Length, $"machine: {peer.asJSON(mm)}");
        }

        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s1", "busy", 1), session("s2", "idle", 5) })));
        await diff(1, ["s1", "s2"], ["\"sessionId\":\"s1\"", "\"sessionId\":\"s2\""]);
        Assert.Contains("\"s2\"", kept(), StringComparison.Ordinal);

        // Only the tokens: the session that changed, and nothing written.
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s1", "busy", 2), session("s2", "idle", 5) })));
        await diff(2, ["s1", "s2"], ["\"input\":2"]);
        Assert.True(kept().Contains("\"input\":1", StringComparison.Ordinal), $"tokens alone were written: {kept()}");

        // The same list again is no change; a state, and a session gone, are written at once with the latest tokens.
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s1", "busy", 2), session("s2", "idle", 5) })));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s1", "idle", 3) })));
        await diff(3, ["s1"], ["\"status\":\"idle\""]);
        string k = kept();
        Assert.True(k.Contains("\"input\":3", StringComparison.Ordinal) && !k.Contains("\"s2\"", StringComparison.Ordinal), $"kept: {k}");
        // A list in another order is told by its ids alone.
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s2", "idle", 5), session("s1", "idle", 3) })));
        await diff(4, ["s2", "s1"], ["\"sessionId\":\"s2\""]);
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session("s1", "idle", 3), session("s2", "idle", 5) })));
        await diff(5, ["s1", "s2"], []);

        // Asked for again (a browser that missed one), the whole machine; a page that connects later gets it in its snapshot.
        await browser.send(m(("type", "machine.get"), ("machine", machine)));
        var got = d((await browser.next("machine"))["machine"]);
        Assert.True(got["sessionsSeq"] is 5.0 && l(got["sessions"]).Count == 2, $"machine.get: {peer.asJSON(got)}");
        var later = await h.dial("/ws/client", cookie);
        got = d(l((await later.next("snapshot"))["machines"])[0]);
        Assert.True(got["sessionsSeq"] is 5.0 && l(got["sessions"]).Count == 2, $"snapshot: {peer.asJSON(got)}");
    }

    [Fact]
    public async Task TestTheMessagesOfTheSessionPagingAreRelayed()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, cookie) = await h.registered("1.51.0");
        var waiting = m(("id", "r7"), ("text", "/compact"), ("next", true));
        var session = m(("sessionId", "s1"), ("cwd", "/x"), ("status", "busy"), ("managed", true), ("pendingInputs", 1), ("queuedInputs", new List<object?> { waiting }));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        var got = d((await browser.next("machine"))["machine"]);
        Assert.True(d(l(got["sessions"])[0]).ContainsKey("queuedInputs"), $"the waiting inputs reach the browser: {peer.asJSON(got)}");

        // An older gasho-daemon, which does not say it can, is not sent it.
        var cancel = m(("type", "session.cancelInput"), ("requestId", "a"), ("machine", machine), ("sessionId", "s1"), ("inputId", "r7"));
        await browser.send(cancel);
        Assert.Equal("この working server の gasho-daemon は古いため、送った指示を取り消せません。gasho-daemon を更新してください。", d((await browser.next("command.result"))["result"])["error"]);
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canCancelInput", true)));
        Assert.Equal(true, d((await browser.next("machine"))["machine"])["canCancelInput"]);
        cancel["requestId"] = "b";
        await browser.send(cancel);
        var @event = d((await browser.next("event"))["event"]);
        Assert.True((string?)@event["event"] == "Gasho:session.cancelInput" && ((string)@event["summary"]!).StartsWith("/compact (by ", StringComparison.Ordinal), peer.asJSON(@event));
        var relayed = await daemon.next("session.cancelInput");
        Assert.True((string?)relayed["inputId"] == "r7" && (string?)relayed["sessionId"] == "s1" && (string?)relayed["requestId"] != "b", peer.asJSON(relayed));
        await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", true)))));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "b" && d(r["result"])["ok"] is true, peer.asJSON(r));

        // The turns are asked for only by a page that wants them, and come back with the page.
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 80)));
        var plain = await daemon.next("transcript.get");
        Assert.False(plain.ContainsKey("turns"), $"not asked: {peer.asJSON(plain)}");
        await daemon.send(m(("type", "transcript.page"), ("requestId", plain["requestId"]), ("sessionId", "s1"), ("entries", new List<object?>()), ("start", 0), ("total", 0)));
        await browser.next("transcript.page");
        await browser.send(m(("type", "transcript.get"), ("machine", machine), ("sessionId", "s1"), ("limit", 80), ("turns", true)));
        var get = await daemon.next("transcript.get");
        Assert.Equal(true, get["turns"]);
        var turn = m(("index", 0), ("uuid", "u1"), ("prompt", "直して"), ("title", m(("text", "直して commit"), ("state", "done"), ("by", "haiku"))));
        await daemon.send(m(("type", "transcript.page"), ("requestId", get["requestId"]), ("sessionId", "s1"), ("entries", new List<object?>()), ("start", 0), ("total", 0), ("turns", new List<object?> { turn })));
        Assert.Single(l((await browser.next("transcript.page"))["turns"]));

        // A turn goes where the conversation's appends go: to the pages that show it.
        var other = await h.dial("/ws/client", cookie);
        await other.next("snapshot");
        await browser.send(m(("type", "transcript.watch"), ("sessions", new List<object?> { m(("machine", machine), ("sessionId", "s1")) })));
        await other.send(m(("type", "transcript.watch"), ("sessions", new List<object?>())));
        await browser.notSent("transcript.turn");
        await daemon.send(m(("type", "transcript.turn"), ("sessionId", "s1"), ("turn", turn)));
        var told = await browser.next("transcript.turn");
        Assert.True((string?)told["machine"] == machine && (string?)told["sessionId"] == "s1" && (string?)d(told["turn"])["uuid"] == "u1", peer.asJSON(told));
        await other.notSent("transcript.turn");
        // One without its turn is not relayed.
        await daemon.send(m(("type", "transcript.turn"), ("sessionId", "s1")));
        await browser.notSent("transcript.turn");
    }

    // The Beta feature session-tab-pin (docs/session-tab-pin.md): a session's pinned reaches the browsers as gasho-daemon
    // tells it, and pinning is relayed to a gasho-daemon that says it can, and recorded with the session's name.
    [Fact]
    public async Task TestPinningASessionIsRelayed()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.90.0");
        var session = m(("sessionId", "s1"), ("cwd", "/x"), ("status", "idle"), ("managed", true), ("name", "指示"), ("pinned", true));
        await daemon.send(m(("type", "sessions"), ("sessions", new List<object?> { session })));
        var got = d((await browser.next("machine"))["machine"]);
        Assert.True(Equals(d(l(got["sessions"])[0])["pinned"], true), $"pinned reaches the browser: {peer.asJSON(got)}");

        // An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
        var pin = m(("type", "session.pin"), ("requestId", "a"), ("machine", machine), ("sessionId", "s1"), ("pinned", false));
        await browser.send(pin);
        var r = await browser.next("command.result");
        Assert.True((string?)d(r["result"])["error"] == "この working server の gasho-daemon は古いため、タブを固定できません。gasho-daemon を更新してください。", $"older: {peer.asJSON(r)}");
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canPinSessions", true)));
        var mm = d((await browser.next("machine"))["machine"]);
        Assert.True(Equals(mm.GetValueOrDefault("canPinSessions"), true), $"capabilities: {peer.asJSON(mm)}");
        pin["requestId"] = "b";
        await browser.send(pin);
        var e = d((await browser.next("event"))["event"]);
        Assert.True((string?)e["event"] == "Gasho:session.pin" && ((string)e["summary"]!).StartsWith("指示 [unpin] (by ", StringComparison.Ordinal), $"audit: {peer.asJSON(e)}");
        var relayed = await daemon.next("session.pin");
        Assert.True(Equals(relayed["pinned"], false) && (string?)relayed["sessionId"] == "s1" && (string?)relayed["requestId"] != "b", $"relayed: {peer.asJSON(relayed)}");
        await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", true)))));
        r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "b" && Equals(d(r["result"])["ok"], true), $"result: {peer.asJSON(r)}");
    }

    // The clone palette (docs/clone-palette.md): the repositories a working server's gh can clone are asked
    // of a gasho-daemon that says it can, and not of an older one; the list is not recorded as an operation.
    [Fact]
    public async Task TestTheRepositoriesGhCanCloneAreAskedOfTheWorkingServer()
    {
        await using var h = await hubT.start();
        var (machine, daemon, browser, _) = await h.registered("1.52.0");

        // An older gasho-daemon, which does not say it can, is not sent it: it would not answer.
        var ask = m(("type", "repo.cloneable"), ("requestId", "a"), ("machine", machine));
        await browser.send(ask);
        Assert.Equal("この working server の gasho-daemon は古いため、GitHub のリポジトリの一覧を出せません。gasho-daemon を更新してください。", d((await browser.next("command.result"))["result"])["error"]);
        await daemon.send(m(("type", "capabilities"), ("canLaunch", true), ("canListCloneable", true)));
        Assert.Equal(true, d((await browser.next("machine"))["machine"])["canListCloneable"]);

        // Had the first been relayed, it would come first, and its answer would go back as "a".
        ask["requestId"] = "b";
        await browser.send(ask);
        var relayed = await daemon.next("repo.cloneable");
        Assert.True((string?)relayed["requestId"] != "b" && !relayed.ContainsKey("machine"), peer.asJSON(relayed));
        var repos = new List<object?> { m(("owner", "4rtofl"), ("name", "Gasho.Web"), ("language", "TypeScript")) };
        await daemon.send(m(("type", "command.result"), ("requestId", relayed["requestId"]), ("result", m(("ok", true), ("cloneable", repos)))));
        var r = await browser.next("command.result");
        Assert.True((string?)r["requestId"] == "b" && (string?)r["machine"] == machine && l(d(r["result"])["cloneable"]).Count == 1, peer.asJSON(r));
        // Only a read: no operation is recorded.
        await browser.notSent("event");
    }

    [Fact]
    public async Task TestTranscriptAppendsGoToThePagesThatShowTheConversation()
    {
        await using var h = await hubT.start();
        var (machine, daemon, a, cookie) = await h.registered("1.0.0");
        async Task<peer> browserOf()
        {
            var p = await h.dial("/ws/client", cookie);
            await p.next("snapshot");
            return p;
        }
        var b = await browserOf();
        var old = await browserOf();
        Task watch(peer p, params string[] sessions) =>
            p.send(m(("type", "transcript.watch"), ("sessions", sessions.Select(s => (object?)m(("machine", machine), ("sessionId", s))).ToList())));
        Task added(string session) => daemon.send(m(("type", "transcript.append"), ("sessionId", session),
            ("entries", new List<object?> { m(("uuid", "u"), ("role", "assistant"), ("blocks", new List<object?>())) })));
        async Task got(peer p, string session)
        {
            var mm = await p.next("transcript.append");
            Assert.True((string?)mm["machine"] == machine && (string?)mm["sessionId"] == session && l(mm["entries"]).Count == 1, peer.asJSON(mm));
        }

        // A shows x, B the home screen.
        await watch(a, "x");
        await watch(b);
        await a.notSent("transcript.append");
        await b.notSent("transcript.append");
        await added("x");
        await got(a, "x");
        await got(old, "x");
        await b.notSent("transcript.append");
        // What no page shows reaches the older screen only.
        await added("y");
        await got(old, "y");
        await a.notSent("transcript.append");
        await b.notSent("transcript.append");

        // A list that is not one is not taken.
        await a.send(m(("type", "transcript.watch"), ("sessions", "x")));
        await a.send(m(("type", "transcript.watch"), ("sessions", new List<object?> { m(("machine", machine)) })));
        await a.notSent("transcript.append");
        await added("x");
        await got(a, "x");
        await got(old, "x");

        // A closed x.
        await watch(a);
        await a.notSent("transcript.append");
        await added("x");
        await got(old, "x");
        await a.notSent("transcript.append");

        // Connected again, as after gasho-hub restarted: everything, until the page says again what it shows.
        a.c.Abort();
        var again = await browserOf();
        await added("y");
        await got(again, "y");
        await got(old, "y");
        await watch(again, "x");
        await again.notSent("transcript.append");
        await added("y");
        await got(old, "y");
        await again.notSent("transcript.append");
        await added("x");
        await got(again, "x");
    }

    // A session at work is told with when its work started and the tokens it had written then (work), the same to every
    // browser and through waiting for an answer and a restart of gasho-hub, until its work ends. docs/sessions.md.
    [Fact]
    public async Task TestASessionAtWorkIsToldWhenItsWorkStartedAndItsTokensThen()
    {
        await using var h = await hubT.start();
        var (machine, token) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");
        peer daemon = null!, browser = null!;
        async Task connect()
        {
            browser = await h.dial("/ws/client", cookie);
            await browser.next("snapshot");
            daemon = await h.dial("/ws/daemon");
            await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "1.10.0")));
            await daemon.next("welcome");
            await browser.next("machine");
        }
        await connect();
        static Dictionary<string, object?> session(string id, string status, object? output, params object?[] more)
        {
            var s = m(("sessionId", id), ("cwd", "/x"), ("status", status));
            if (output is not null)
            {
                s["tokens"] = m(("input", 1), ("output", output), ("cacheWrite", 0), ("cacheRead", 0));
            }
            for (int i = 0; i + 1 < more.Length; i += 2)
            {
                s[(string)more[i]!] = more[i + 1];
            }
            return s;
        }
        static Dictionary<string, Dictionary<string, object?>?> told(Dictionary<string, object?> mm) =>
            l(mm["sessions"]).Select(d).ToDictionary(s => (string)s["sessionId"]!, s => s.GetValueOrDefault("work") as Dictionary<string, object?>);
        async Task<Dictionary<string, Dictionary<string, object?>?>> send(params object?[] list)
        {
            await daemon.send(m(("type", "sessions"), ("sessions", list.ToList())));
            return told(d((await browser.next("machine"))["machine"]));
        }
        object?[] codex = ["agent", "codex"];

        // Out of work: no work. Into it: from now, with the tokens written so far; without tokens (Claude Code's not
        // counted yet) none, and Codex's (none reported yet) from none.
        var work = await send(session("s1", "idle", 100), session("s2", "idle", null), session("s3", "idle", null, codex));
        Assert.True(work["s1"] is null && work["s2"] is null && work["s3"] is null, $"idle: {peer.asJSON(work)}");
        double before = DateTimeOffset.UtcNow.ToUnixTimeMilliseconds();
        work = await send(session("s1", "busy", 100), session("s2", "busy", null), session("s3", "busy", null, codex));
        var started = work["s1"]!["startedAt"];
        Assert.True(started is double f && f >= before && work["s1"]!["outputTokens"] is 100.0, $"busy: {peer.asJSON(work["s1"])}");
        Assert.True(!work["s2"]!.ContainsKey("outputTokens") && work["s2"]!["startedAt"] is not null, $"busy without tokens: {peer.asJSON(work["s2"])}");
        Assert.True(work["s3"]!["outputTokens"] is 0.0, $"busy, Codex: {peer.asJSON(work["s3"])}");

        // The tokens and the waiting are the same work; tokens that come later are not its count's start. A browser that
        // connects then is told the same.
        await Task.Delay(5, TestContext.Current.CancellationToken);
        await send(session("s1", "busy", 180), session("s2", "busy", 20), session("s3", "busy", 7, codex));
        work = await send(session("s1", "waiting", 200), session("s2", "busy", 30), session("s3", "busy", 9, codex));
        Assert.True(Equals(work["s1"]!["startedAt"], started) && work["s1"]!["outputTokens"] is 100.0 && work["s3"]!["outputTokens"] is 0.0, $"waiting: {peer.asJSON(work)}");
        Assert.False(work["s2"]!.ContainsKey("outputTokens"), $"tokens that came later: {peer.asJSON(work["s2"])}");
        var later = await h.dial("/ws/client", cookie);
        var got = told(d(l((await later.next("snapshot"))["machines"])[0]));
        Assert.True(Equals(got["s1"]!["startedAt"], started) && got["s1"]!["outputTokens"] is 100.0, $"snapshot: {peer.asJSON(got)}");

        // Through a restart of gasho-hub, from the list kept in hub.db, and on as the working server tells it again.
        await h.restart();
        await connect();
        work = await send(session("s1", "busy", 250), session("s2", "idle", 40), session("s3", "busy", 12, codex));
        Assert.True(Equals(work["s1"]!["startedAt"], started) && work["s1"]!["outputTokens"] is 100.0, $"after a restart: {peer.asJSON(work["s1"])}");

        // Its end takes it away; the next work starts anew.
        Assert.Null(work["s2"]);
        work = await send(session("s1", "idle", 260), session("s2", "busy", 40), session("s3", "busy", 12, codex));
        Assert.True(work["s1"] is null && work["s2"]!["outputTokens"] is 40.0, $"ended, and started: {peer.asJSON(work)}");
        await Task.Delay(5, TestContext.Current.CancellationToken);
        work = await send(session("s1", "busy", 260), session("s2", "busy", 40), session("s3", "busy", 12, codex));
        Assert.True(!Equals(work["s1"]!["startedAt"], started) && work["s1"]!["outputTokens"] is 260.0, $"the next work: {peer.asJSON(work["s1"])}");
    }

    [Fact]
    public async Task TestNothingIsSentOnceTheRelayStops()
    {
        await using var h = await hubT.start();
        var (machine, token) = h.machine("ubuntu");
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        await browser.next("snapshot");
        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "0.37.0")));
        await daemon.next("welcome");
        await browser.next("machine");
        await browser.next("plugins");

        h.Hub.Stop();
        daemon.c.Abort();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => browser.nextText(TimeSpan.FromMilliseconds(500)));
    }

    // The snapshot is written as Go writes a map: its keys in order. The list of the Beta features is empty here, so that
    // what is told of them does not follow features.json.
    [Fact]
    public async Task TestTheSnapshotIsAnObjectWithItsKeysInOrder()
    {
        await using var h = await hubT.start(new relay.Sources { Beta = beta.Parse("{\"features\":[],\"concluded\":[]}"u8.ToArray()) });
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        string want = """{"beta":{"channel":"beta","features":[],"concluded":[]},"catalog":{"plugins":[]},"events":[],"heartbeat":true,"machines":[],"memory":{},"notifications":[],"operations":[],"pluginEvents":[],"plugins":[],"push":{"subscriptions":[]},"server":{"agentDefaults":{},"defaultAgent":"claude","headings":[{"id":"in-progress","title":"進行中"},{"id":"in-review","title":"レビュー待ち"}],"homeNotificationKinds":["done","permission","idle","error"],"pluginApi":"1.30","releaseChannel":"beta","update":{"canUpdate":false,"reason":"リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して go build し直し、Gasho サーバーを動かし直してください。"},"version":"VERSION"},"type":"snapshot","usage":{}}""";
        Assert.Equal(want.Replace("VERSION", version.Version), await browser.nextText(TimeSpan.FromSeconds(5)));

        // A screen that asks for the latest operations only is told when the instructions were sent.
        var latest = await h.dial("/ws/client?operations=latest", cookie);
        var snapshot = await latest.next("snapshot");
        Assert.Empty((List<object?>)snapshot["sentAt"]!);
    }

    [Fact]
    public async Task TestAConnectionOfTheSameWorkingServerReplacesTheOneBefore()
    {
        await using var h = await hubT.start();
        var (machine, token) = h.machine("ubuntu");
        var first = await h.dial("/ws/daemon");
        await first.send(m(("type", "hello"), ("machineId", machine), ("token", token)));
        await first.next("welcome");
        var second = await h.dial("/ws/daemon");
        await second.send(m(("type", "hello"), ("machineId", machine), ("token", token)));
        await second.next("welcome");
        Assert.Equal((4002, "replaced by a new connection"), await first.closed());
    }

    [Fact]
    public async Task TestTheConnectionsOfADeviceRevokedAreClosedAndItsMachineRemoved()
    {
        await using var h = await hubT.start();
        var (machine, token) = h.machine("ubuntu");
        var (phone, cookie) = h.browser("iPhone");
        var (_, other) = h.browser("iPad");
        var browser = await h.dial("/ws/client", cookie);
        await browser.next("snapshot");
        var watching = await h.dial("/ws/client", other);
        await watching.next("snapshot");
        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token)));
        await daemon.next("welcome");
        await watching.next("machine");

        h.Hub.DeviceRevoked(machine);
        Assert.Equal((4001, "registration revoked"), await daemon.closed());
        Assert.Equal(m(("type", "machine.removed"), ("id", machine)), await watching.next("machine.removed"));
        h.Hub.DeviceRevoked(phone);
        Assert.Equal((4401, "registration revoked"), await browser.closed());
        await watching.notSent("machine.removed");
    }

    [Fact]
    public async Task TestABrowserIsAnsweredItsPing()
    {
        await using var h = await hubT.start();
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        await browser.next("snapshot");
        await browser.send(m(("type", "ping")));
        Assert.Equal(m(("type", "pong")), await browser.next(""));
    }

    // The registration table (Table.cs): a type is taken by one feature, and hello by the skeleton.
    [Fact]
    public void TestATypeOfMessageIsRegisteredOnce()
    {
        Assert.Contains("ping", relay.Hub.registered().Client);
        Assert.DoesNotContain("hello", relay.Hub.registered().Daemon);
        Assert.Throws<InvalidOperationException>(() => relay.Hub.Client(static (_, _) => { }, "ping"));
        Assert.Throws<InvalidOperationException>(() => relay.Hub.Daemon(static (_, _) => { }, "hello"));
    }

    // conn.go's parse: JSON.parse(String(data)) of the TypeScript gasho-hub.
    [Fact]
    public void TestAMessageIsReadAsTheTypeScriptGashoHubReadIt()
    {
        static (Dictionary<string, object?> Msg, Dictionary<string, json.RawMessage>? Raw)? parse(string text, bool daemon) =>
            relay.parse(Encoding.UTF8.GetBytes(text), daemon);

        Assert.Null(parse("{nope", false));
        Assert.Empty(parse("[1, 2]", false)!.Value.Msg);
        Assert.Empty(parse("null", true)!.Value.Msg);
        var said = parse("""{"type": "x", "n": 1, "type": "y"}""", false)!.Value;
        Assert.Equal(m(("type", "y"), ("n", 1.0)), said.Msg);
        Assert.Null(said.Raw);
        // A gasho-daemon's page is kept as it came.
        var page = parse("""{"type":"transcript.page","entries": [ {"a": 1} ]}""", true)!.Value;
        Assert.Equal(m(("type", "transcript.page")), page.Msg);
        Assert.Equal("""[ {"a": 1} ]""", Encoding.UTF8.GetString(page.Raw!["entries"].Bytes));
        // From a browser, it is decoded as any other.
        Assert.Null(parse("""{"type":"transcript.page"}""", false)!.Value.Raw);
        Assert.Equal("""{"a":{"b":"<"},"n":7,"s":"t"}""", Encoding.UTF8.GetString(relay.@object(("a", m(("b", "<"))), ("n", 7L), ("s", json.RawMessage.Of("\"t\"")))));
    }
}
