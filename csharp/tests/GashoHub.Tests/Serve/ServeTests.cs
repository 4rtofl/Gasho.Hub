// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/serve/serve_test.go, and what 4rtofl/Gasho.Hub#205 tries of the C# gasho-hub: the relay and the API side by
// side on Kestrel, a path of neither answered as the Go gasho-hub answers it, and messages of 16 MB through the relay
// both ways.

namespace Gasho.Hub.Tests.Serve;

using System.Net;
using System.Net.Sockets;
using System.Net.WebSockets;
using System.Text;
using Gasho.Hub.App;
using Gasho.Hub.Config;
using Gasho.Hub.Files;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.Origins;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Serve;
using Gasho.Hub.Version;
using Gasho.Hub.WebSocket;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

/// <summary>The parts of serve_test.go that origins_test.go uses too: the handler of `start` on a temporary hub.db,
/// asking it, and opening a WebSocket to it.</summary>
static class serveT
{
    static readonly HttpClient client = new(new SocketsHttpHandler { UseCookies = false, AllowAutoRedirect = false });

    /// <summary>What an HTTP request was answered.</summary>
    internal sealed record answer(int Status, HttpResponseMessage Res, string Body)
    {
        /// <summary>The header's first value ("" for none), of the answer or of its body.</summary>
        internal string Header(string name) =>
            Res.Headers.TryGetValues(name, out var v) || Res.Content.Headers.TryGetValues(name, out v) ? v.First() : "";

        /// <summary>All the header's values.</summary>
        internal List<string> Values(string name) =>
            Res.Headers.TryGetValues(name, out var v) || Res.Content.Headers.TryGetValues(name, out v) ? [.. v] : [];

        public override string ToString() => $"{Status} {Res.Headers}{Res.Content.Headers} {Body}";
    }

    internal static async Task<answer> ask(string method, string url, Dictionary<string, string>? headers = null, string? body = null)
    {
        using var req = new HttpRequestMessage(new HttpMethod(method), url);
        if (body is not null)
        {
            req.Content = new StringContent(body);
            req.Content.Headers.ContentType = null;
        }
        foreach (var (k, v) in headers ?? [])
        {
            if (k == "Host")
            {
                if (v != "")
                {
                    req.Headers.Host = v;
                }
            }
            else if (k == "Content-Type" && req.Content is not null)
            {
                req.Content.Headers.TryAddWithoutValidation(k, v);
            }
            else
            {
                req.Headers.TryAddWithoutValidation(k, v);
            }
        }
        var ct = TestContext.Current.CancellationToken;
        var res = await client.SendAsync(req, ct);
        return new answer((int)res.StatusCode, res, await res.Content.ReadAsStringAsync(ct));
    }

    /// <summary>Opens a WebSocket to url (http://...): the connection, or the status it was refused with (0: none).
    /// </summary>
    internal static async Task<(ClientWebSocket? Conn, int Status)> dial(string url, Dictionary<string, string>? headers = null)
    {
        var c = TestServer.Client();
        foreach (var (k, v) in headers ?? [])
        {
            c.Options.SetRequestHeader(k, v);
        }
        using var timeout = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);
        timeout.CancelAfter(TimeSpan.FromSeconds(10));
        try
        {
            await c.ConnectAsync(new Uri("ws" + url[4..]), timeout.Token);
            return (c, 0);
        }
        catch (WebSocketException)
        {
            int status = (int)c.HttpStatusCode;
            c.Dispose();
            return (null, status);
        }
    }

    /// <summary>The handler of `start` on a temporary hub.db (in dir), with gasho-web on 7740 and the relay's Serve
    /// given.</summary>
    internal static async Task<(TestServer S, app.App App)> server(T t, ws.Serve? serve)
    {
        string dir = t.TempDir();
        var a = app.New(Path.Combine(dir, "data", "hub.db"));
        app.Migrate(a);
        var relay = new ws.Relay { Serve = serve };
        var s = await TestServer.Start(Hub.Serve.serve.Handler(a.ServeHTTP, relay.ServeHTTP, new files.Files { WebPort = 7740 }.ServeHTTP));
        return (s, a);
    }
}

[Collection(EnvCollection.Name)]
public sealed class ServeTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    static readonly HttpClient client = new(new SocketsHttpHandler { UseCookies = false, AllowAutoRedirect = false });

    static async Task<(HttpStatusCode Status, string Body, HttpResponseMessage Res)> get(string url, HttpMethod? method = null, params (string, string)[] headers)
    {
        using var req = new HttpRequestMessage(method ?? HttpMethod.Get, url);
        foreach (var (k, v) in headers)
        {
            req.Headers.TryAddWithoutValidation(k, v);
        }
        var ct = TestContext.Current.CancellationToken;
        var res = await client.SendAsync(req, ct);
        return (res.StatusCode, await res.Content.ReadAsStringAsync(ct), res);
    }

    [Fact]
    public async Task TestTheRelayAndTheAPIAnswerSideBySideAndAPathOfNeitherAsTheGoGashoHubDoes()
    {
        var cfg = new config.Config
        {
            Host = "127.0.0.1",
            Port = TestServer.FreePort(),
            DBFile = Path.Combine(t.TempDir(), "hub.db"),
            Origins = new origins.Policy { WebPort = origins.DefaultWebPort },
        };
        // Nothing is looked up on the network: the latest versions, and the plugin catalog (gh is not there).
        t.Setenv("GASHO_LATEST_CHECK", "off");
        t.Setenv("GASHO_GH_BIN", Path.Combine(t.TempDir(), "no-gh"));
        cfg.PluginsDir = Path.Combine(t.TempDir(), "plugins");
        cfg.PluginCacheDir = Path.Combine(t.TempDir(), "plugin-cache");
        var setup = new selfupdate.Setup { Install = install.Repo("gasho-hub"), Layout = install.LayoutIn(t.TempDir()) };
        using var stopping = new CancellationTokenSource();
        var served = Task.Run(() => serve.Start(stopping.Token, cfg, setup), TestContext.Current.CancellationToken);
        string url = $"http://127.0.0.1:{cfg.Port}";
        HttpStatusCode status = 0;
        string body = "";
        HttpResponseMessage? res = null;
        for (int i = 0; i < 200 && status != HttpStatusCode.OK; i++)
        {
            try
            {
                (status, body, res) = await get(url + "/api/health");
            }
            catch (HttpRequestException)
            {
                Assert.False(served.IsCompleted, served.Exception?.ToString());
                await Task.Delay(50, TestContext.Current.CancellationToken);
            }
        }
        Assert.Equal(HttpStatusCode.OK, status);
        Assert.Equal($"{{\"ok\":true,\"version\":\"{version.Version}\",\"protocol\":1,\"channel\":\"beta\"}}", body);
        Assert.Equal("application/json; charset=utf-8", res!.Content.Headers.ContentType!.ToString());
        Assert.Equal("no-store", res.Headers.CacheControl!.ToString());
        Assert.Matches("^[0-9a-f]{32}$", res.Headers.GetValues("X-Request-Id").Single());
        Assert.Equal(body.Length, res.Content.Headers.ContentLength);
        Assert.False(res.Headers.Contains("Server"));
        // A request id a load balancer gave is kept; one that could forge a log line is not.
        (_, _, res) = await get(url + "/api/health", null, ("X-Request-Id", "lb-1.2:3_x"));
        Assert.Equal("lb-1.2:3_x", res.Headers.GetValues("X-Request-Id").Single());

        // The API: a path it has not, or a method its route does not answer.
        foreach (var (method, path) in new[] { (HttpMethod.Get, "/api/nope"), (HttpMethod.Post, "/api/health"), (HttpMethod.Get, "/api/") })
        {
            (status, body, res) = await get(url + path, method);
            Assert.Equal(HttpStatusCode.NotFound, status);
            Assert.Equal("{\"error\":\"not found\"}", body);
            Assert.Equal("application/json; charset=utf-8", res.Content.Headers.ContentType!.ToString());
        }
        // The screen: a file (with an extension) is 404, the media are for registered browsers only; any other path
        // shows the way to gasho-web.
        foreach (var path in (string[])["/app.js", "/assets/index-1.css"])
        {
            (status, body, res) = await get(url + path);
            Assert.Equal(HttpStatusCode.NotFound, status);
            Assert.Equal("not found", body);
            Assert.Equal("text/plain; charset=utf-8", res.Content.Headers.ContentType!.ToString());
        }
        (status, body, res) = await get(url + "/media/x");
        Assert.Equal(HttpStatusCode.Unauthorized, status);
        Assert.Equal("this browser is not registered", body);
        (status, body, res) = await get(url + "/nope");
        Assert.Equal(HttpStatusCode.OK, status);
        Assert.Contains("<a href=\"http://127.0.0.1:7740/\">http://127.0.0.1:7740/</a>", body, StringComparison.Ordinal);
        Assert.Equal("text/html; charset=utf-8", res.Content.Headers.ContentType!.ToString());
        (status, body, _) = await get(url + "/nope", HttpMethod.Post);
        Assert.Equal(HttpStatusCode.MethodNotAllowed, status);
        Assert.Equal("method not allowed", body);

        // The relay: any request to open a WebSocket, but to /ws/daemon and /ws/client, is refused with 403.
        foreach (var path in (string[])["/ws/other", "/api/health", "/"])
        {
            (status, body, _) = await get(url + path, null, ("Connection", "Upgrade"), ("Upgrade", "websocket"));
            Assert.Equal(HttpStatusCode.Forbidden, status);
            Assert.Equal("", body);
        }
        (status, body, _) = await get(url + "/ws/daemon", null, ("Connection", "Upgrade"), ("Upgrade", "websocket"));
        Assert.Equal(HttpStatusCode.BadRequest, status);
        Assert.Equal("unsupported WebSocket protocol version (only 13 is supported): \"\"\n", body);
        using (var daemon = TestServer.Client())
        {
            await daemon.ConnectAsync(new Uri($"ws://127.0.0.1:{cfg.Port}/ws/daemon"), CancellationToken.None);
            Assert.Equal(WebSocketState.Open, daemon.State);
            // It stops with the connection open: the relay ends it.
            stopping.Cancel();
            await served.WaitAsync(TimeSpan.FromSeconds(25), TestContext.Current.CancellationToken);
        }
    }

    // apps/hub/test/service.test.ts:186 (4rtofl/Gasho.Legacy 3cbef57): a port counts as in use while something
    // listens on it.
    [Fact]
    public void TestAPortCountsAsInUseWhileSomethingListensOnIt()
    {
        var held = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
        held.Bind(new IPEndPoint(IPAddress.Loopback, 0));
        held.Listen();
        int p = ((IPEndPoint)held.LocalEndPoint!).Port;
        // Not a failure of a version on trial: the service tries again.
        var err = Assert.Throws<serve.ErrPortInUse>(() => serve.Bind("127.0.0.1", p).Dispose());
        Assert.Equal($"port {p} on 127.0.0.1 is in use (another Gasho server?); trying again later", err.Message);
        held.Dispose();
        serve.Bind("127.0.0.1", p).Dispose();
    }

    // A program that has 0.0.0.0 for IPv4 alone (gasho-web, on 7740) has the port of gasho-hub on 0.0.0.0 too, though
    // macOS would let [::] open beside it (#31).
    [Fact]
    public void TestAPortHeldForIPv4AloneCountsAsInUse()
    {
        using var held = new Socket(AddressFamily.InterNetwork, SocketType.Stream, ProtocolType.Tcp);
        held.Bind(new IPEndPoint(IPAddress.Any, 0));
        held.Listen();
        int p = ((IPEndPoint)held.LocalEndPoint!).Port;
        Assert.Throws<serve.ErrPortInUse>(() => serve.Bind("0.0.0.0", p).Dispose());
    }

    [Fact]
    public async Task TestTheAPIAnswersHealthWithItsVersionAndNotFoundForTheRest()
    {
        var (s, a) = await serveT.server(t, null);
        await using var _s = s;
        using var _a = a;
        var got = await serveT.ask("GET", s.URL + "/api/health");
        Assert.True(got.Status == 200 && got.Header("Content-Type") == "application/json; charset=utf-8" && got.Header("Cache-Control") == "no-store", got.ToString());
        var health = json.Unmarshal(got.Body) as Dictionary<string, object?>;
        Assert.True(health is not null && health["ok"] is true && (string?)health["version"] == version.Version, got.Body);
        foreach (var (method, path) in new (string, string)[] { ("POST", "/api/health"), ("GET", "/api/nothing-here"), ("DELETE", "/api/x/y") })
        {
            got = await serveT.ask(method, s.URL + path);
            Assert.True(got.Status == 404 && got.Body.Trim() == "{\"error\":\"not found\"}", $"{method} {path}: {got}");
        }
        // The global middleware is gone: any host name is served, and no header is added.
        got = await serveT.ask("GET", s.URL + "/api/health", new() { ["Host"] = "gasho.example" });
        Assert.True(got.Status == 200 && got.Header("X-Frame-Options") == "" && got.Header("X-Content-Type-Options") == "", $"another host: {got}");
    }

    // gasho-web serves the screen (4rtofl/Gasho.Epic#4): a browser that opens the Gasho server is shown a link to it, on
    // the host name it opened the Gasho server with; it is not redirected. A file of the screen asked for by a page of
    // before is not found.
    [Fact]
    public async Task TestABrowserThatOpensTheGashoServerIsShownWhereGashoWebIs()
    {
        var (s, a) = await serveT.server(t, null);
        await using var _s = s;
        using var _a = a;
        foreach (var (path, host, link) in new (string, string, string)[]
        {
            ("/", "", "http://127.0.0.1:7740/"),
            ("/sessions/x", "gasho.example:7742", "http://gasho.example:7740/"),
            ("/", "gasho.example", "http://gasho.example:7740/"),
            ("/ws/client", "[::1]:7742", "http://[::1]:7740/"),
        })
        {
            var got = await serveT.ask("GET", s.URL + path, new() { ["Host"] = host });
            Assert.True(got.Status == 200 && got.Header("Content-Type") == "text/html; charset=utf-8" && got.Header("Cache-Control") == "no-store"
                && got.Body.Contains($"<a href=\"{link}\">", StringComparison.Ordinal) && got.Body.Contains("gasho-web に移りました", StringComparison.Ordinal), $"{path} ({host}): {got}");
        }
        var head = await serveT.ask("HEAD", s.URL + "/");
        Assert.True(head.Status == 200 && head.Body == "", $"HEAD: {head}");
        foreach (string path in (string[])["/assets/index-AbCd1234.js", "/sw.js", "/manifest.webmanifest", "/index.html"])
        {
            var got = await serveT.ask("GET", s.URL + path);
            Assert.True(got.Status == 404 && got.Body == "not found", $"{path}: {got}");
        }
        Assert.Equal(405, (await serveT.ask("POST", s.URL + "/")).Status);
        // A plugin's files are for registered browsers only.
        var plugin = await serveT.ask("GET", s.URL + "/plugins/x/0123456789abcdef/web.js");
        Assert.True(plugin.Status == 401 && plugin.Body == "this browser is not registered", $"a plugin's file: {plugin}");
    }

    [Fact]
    public async Task TestTheRelayTakesConnectionsOnItsTwoPaths()
    {
        var kinds = System.Threading.Channels.Channel.CreateUnbounded<ws.Kind>();
        var (s, a) = await serveT.server(t, async (conn, kind, r, ct) =>
        {
            kinds.Writer.TryWrite(kind);
            await ws.Hold(conn, kind, r, ct);
        });
        await using var _s = s;
        using var _a = a;
        foreach (var (path, want) in new (string, ws.Kind)[] { ("/ws/daemon", ws.Daemon), ("/ws/client", ws.Client) })
        {
            var (conn, status) = await serveT.dial(s.URL + path);
            Assert.True(conn is not null, $"{path}: {status}");
            Assert.Equal(want, await kinds.Reader.ReadAsync(TestContext.Current.CancellationToken));
            await conn.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
            conn.Dispose();
        }
        // The browser's page must be of this server; a working server's gasho-daemon sends no Origin.
        string host = s.URL["http://".Length..];
        var (same, sameStatus) = await serveT.dial(s.URL + "/ws/client", new() { ["Origin"] = "http://" + host });
        Assert.True(same is not null, $"same origin: {sameStatus}");
        await same.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        same.Dispose();
        foreach (var (path, origin) in new (string, string)[] { ("/ws/client", "http://evil.example"), ("/ws/nothing-here", "") })
        {
            var (conn, status) = await serveT.dial(s.URL + path, origin != "" ? new() { ["Origin"] = origin } : null);
            Assert.True(conn is null && status == 403, $"{path} (Origin {origin}): {status}");
        }
    }

    // The largest message of the TypeScript gasho-hub (16 MB), text and binary, both ways; one byte more is refused.
    [Fact]
    public async Task TestMessagesUpTo16MBPassBothWays()
    {
        var (s, a) = await serveT.server(t, echo);
        await using var _s = s;
        using var _a = a;
        var (conn, status) = await serveT.dial(s.URL + "/ws/daemon");
        Assert.True(conn is not null, $"{status}");
        using var c = conn;
        foreach (var kind in (WebSocketMessageType[])[WebSocketMessageType.Text, WebSocketMessageType.Binary])
        {
            byte[] big = Encoding.ASCII.GetBytes(new string('a', ws.MaxMessage));
            await c.SendAsync(big, kind, true, CancellationToken.None);
            var got = await receive(c);
            Assert.True(got.Type == kind && got.Data.AsSpan().SequenceEqual(big), $"{kind}: {got.Type}, {got.Data.Length} bytes");
        }
        await c.SendAsync(new byte[ws.MaxMessage + 1], WebSocketMessageType.Binary, true, CancellationToken.None);
        var closed = await c.ReceiveAsync(new byte[16], CancellationToken.None);
        Assert.True(closed.MessageType == WebSocketMessageType.Close && c.CloseStatus == (WebSocketCloseStatus)1009, $"one byte more: {c.CloseStatus}");
    }

    [Fact]
    public async Task TestStoppingEndsTheConnections()
    {
        using var relayCtx = new CancellationTokenSource();
        var relay = new ws.Relay { Context = relayCtx.Token };
        await using var s = await TestServer.Start(relay.ServeHTTP);
        var (conn, status) = await serveT.dial(s.URL + "/ws/daemon");
        Assert.True(conn is not null, $"{status}");
        using var c = conn;
        relayCtx.Cancel();
        using var deadline = new CancellationTokenSource(TimeSpan.FromSeconds(5));
        await relay.Wait(deadline.Token);
        bool open;
        try
        {
            var r = await c.ReceiveAsync(new byte[16], deadline.Token);
            open = r.MessageType != WebSocketMessageType.Close;
        }
        catch (WebSocketException)
        {
            open = false;
        }
        Assert.False(open, "the connection is still open");
    }

    /// <summary>Sends back each message as it came.</summary>
    static async Task echo(websocket.Conn conn, ws.Kind kind, HttpRequest r, CancellationToken ct)
    {
        while (true)
        {
            (websocket.MessageType Type, byte[] Data) m;
            try
            {
                m = await conn.Read(ct);
            }
            catch (GoError)
            {
                return;
            }
            await conn.Write(m.Type, m.Data, ct);
        }
    }

    static async Task<(WebSocketMessageType Type, byte[] Data)> receive(ClientWebSocket c)
    {
        var data = new MemoryStream();
        var buffer = new byte[1 << 20];
        while (true)
        {
            var r = await c.ReceiveAsync(buffer, CancellationToken.None);
            data.Write(buffer, 0, r.Count);
            if (r.EndOfMessage)
            {
                return (r.MessageType, data.ToArray());
            }
        }
    }

    // A path with a % that starts no escape is answered as net/http answers a request it cannot read, before any
    // handler: 400, "400 Bad Request" as plain text, and the connection closed. The query is not checked, as
    // url.ParseRequestURI keeps it as it came.
    [Fact]
    public async Task TestAPathWithABrokenEscapeIsAnswered400BeforeAnyHandler()
    {
        int handled = 0;
        await using var s = await TestServer.Start(context =>
        {
            Interlocked.Increment(ref handled);
            context.Response.StatusCode = StatusCodes.Status204NoContent;
            return Task.CompletedTask;
        });
        var url = new Uri(s.URL);
        async Task<string> raw(string target, string headers = "")
        {
            using var tcp = new TcpClient();
            using var cts = CancellationTokenSource.CreateLinkedTokenSource(TestContext.Current.CancellationToken);
            cts.CancelAfter(TimeSpan.FromSeconds(5));
            await tcp.ConnectAsync(url.Host, url.Port, cts.Token);
            var stream = tcp.GetStream();
            await stream.WriteAsync(Encoding.ASCII.GetBytes($"GET {target} HTTP/1.1\r\nHost: {url.Authority}\r\n{headers}\r\n"), cts.Token);
            // Read until the server closes the connection.
            using var all = new MemoryStream();
            await stream.CopyToAsync(all, cts.Token);
            return Encoding.ASCII.GetString(all.ToArray());
        }
        foreach (string target in (string[])["/media/x/%E0%A4%A?path=x", "/x%", "/x%4", "/x%zz/y", "/%G0", "/ws/client%"])
        {
            string res = await raw(target);
            Assert.StartsWith("HTTP/1.1 400 Bad Request\r\n", res);
            Assert.Contains("\r\nContent-Type: text/plain; charset=utf-8\r\n", res);
            Assert.Contains("\r\nConnection: close\r\n", res);
            Assert.DoesNotContain("X-Content-Type-Options", res);
            Assert.EndsWith("\r\n\r\n400 Bad Request", res);
        }
        Assert.Equal(0, handled);
        foreach (string target in (string[])["/x%41", "/%e0%a4%a8", "/x?q=%zz", "/x?%", "/"])
        {
            string res = await raw(target, "Connection: close\r\n");
            Assert.True(res.StartsWith("HTTP/1.1 204 ", StringComparison.Ordinal), $"{target}: {res}");
        }
        Assert.Equal(5, handled);
    }

    // Messages of up to 16 MB (ws.MaxMessage), text and binary, go through the relay both ways; one byte more closes the
    // connection with 1009, as coder/websocket closes it.
    [Fact]
    public async Task TestMessagesOf16MBGoThroughTheRelayBothWays()
    {
        using var ctx = new CancellationTokenSource();
        var relay = new ws.Relay { Context = ctx.Token, Serve = echo };
        await using var s = await TestServer.Start(relay.ServeHTTP);
        using var c = TestServer.Client();
        await c.ConnectAsync(new Uri(s.WS + "/ws/daemon"), CancellationToken.None);
        var text = Encoding.UTF8.GetBytes(new string('a', ws.MaxMessage - 2) + "é");
        Assert.Equal(ws.MaxMessage, text.Length);
        var binary = new byte[ws.MaxMessage];
        new Random(7).NextBytes(binary);
        foreach (var (type, data) in new[] { (WebSocketMessageType.Text, text), (WebSocketMessageType.Binary, binary) })
        {
            await c.SendAsync(data, type, true, CancellationToken.None);
            var got = await receive(c);
            Assert.Equal(type, got.Type);
            Assert.True(data.AsSpan().SequenceEqual(got.Data), $"{type}: {got.Data.Length} bytes back");
        }
        await c.SendAsync(new byte[ws.MaxMessage + 1], WebSocketMessageType.Binary, true, CancellationToken.None);
        var closed = await c.ReceiveAsync(new byte[16], CancellationToken.None);
        Assert.Equal(WebSocketMessageType.Close, closed.MessageType);
        Assert.Equal((WebSocketCloseStatus)1009, c.CloseStatus);
        Assert.Equal($"read limited at {ws.MaxMessage + 1} bytes", c.CloseStatusDescription);
    }
}
