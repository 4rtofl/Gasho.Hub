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
        Assert.Empty((List<object?>)snapshot["machines"]!);

        var daemon = await h.dial("/ws/daemon");
        await daemon.send(m(("type", "hello"), ("machineId", machine), ("token", token), ("daemonVersion", "0.41.0")));
        await daemon.next("welcome");
        var got = (Dictionary<string, object?>)(await browser.next("machine"))["machine"]!;
        Assert.Equal(true, got["connected"]);
        Assert.Equal("0.41.0", got["daemonVersion"]);
        Assert.Equal("ubuntu", got["name"]);

        // The working server goes.
        await daemon.c.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        got = (Dictionary<string, object?>)(await browser.next("machine"))["machine"]!;
        Assert.Equal(false, got["connected"]);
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
