// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/relay_test.go: what the skeleton of the relay does (4rtofl/Gasho.Hub#221). The devices are made
// with package store here, not with /api/pair as Go's tests do (the API is 4rtofl/Gasho.Hub#210's).

namespace Gasho.Hub.Tests.Relay;

using System.Net.WebSockets;
using System.Text;
using Gasho.Hub.App;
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

    /// <summary>A working server said hello and a browser connected, both registered. Go's waits for the plugins the
    /// gasho-daemon is told after its hello too; they are 4rtofl/Gasho.Hub#215's (onPluginDaemonReady).</summary>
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

    // relay_test.go's TestNothingIsSentOnceTheRelayStops, without the plugins told after the hello (plugins.go,
    // 4rtofl/Gasho.Hub#215).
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

        h.Hub.Stop();
        daemon.c.Abort();
        await Assert.ThrowsAnyAsync<OperationCanceledException>(() => browser.nextText(TimeSpan.FromMilliseconds(500)));
    }

    // The snapshot is written as Go writes a map: its keys in order. What the features give (plugins, pluginEvents, beta;
    // the server's headings and channel) is not there until their files fill it in.
    [Fact]
    public async Task TestTheSnapshotIsAnObjectWithItsKeysInOrder()
    {
        await using var h = await hubT.start();
        var (_, cookie) = h.browser("iPhone");
        var browser = await h.dial("/ws/client", cookie);
        string want = """{"catalog":{"plugins":[]},"events":[],"heartbeat":true,"machines":[],"memory":{},"notifications":[],"operations":[],"push":{"subscriptions":[]},"server":{"agentDefaults":{},"defaultAgent":"claude","homeNotificationKinds":["done","permission","idle","error"],"pluginApi":"1.30","update":{"canUpdate":false,"reason":"リポジトリの clone からビルドして動かしているので、Gasho からは更新できません。git pull して go build し直し、Gasho サーバーを動かし直してください。"},"version":"VERSION"},"type":"snapshot","usage":{}}""";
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
