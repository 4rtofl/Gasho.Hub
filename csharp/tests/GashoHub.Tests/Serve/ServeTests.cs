// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What 4rtofl/Gasho.Hub#205 tries of the C# gasho-hub: the relay and the API side by side on Kestrel, a path of neither
// answered as the Go gasho-hub answers it, and messages of 16 MB through the relay both ways.

namespace Gasho.Hub.Tests.Serve;

using System.Net;
using System.Net.WebSockets;
using System.Text;
using Gasho.Hub.Config;
using Gasho.Hub.Origins;
using Gasho.Hub.Serve;
using Gasho.Hub.Version;
using Gasho.Hub.WebSocket;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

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
        using var stopping = new CancellationTokenSource();
        var served = Task.Run(() => serve.Start(stopping.Token, cfg), TestContext.Current.CancellationToken);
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
        // The screen: a file (with an extension), or the media, is 404; any other path shows the way to gasho-web.
        foreach (var path in (string[])["/app.js", "/media/x", "/assets/index-1.css"])
        {
            (status, body, res) = await get(url + path);
            Assert.Equal(HttpStatusCode.NotFound, status);
            Assert.Equal("not found", body);
            Assert.Equal("text/plain; charset=utf-8", res.Content.Headers.ContentType!.ToString());
        }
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
