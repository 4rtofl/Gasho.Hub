// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/ws/ws_test.go.

namespace Gasho.Hub.Tests.Ws;

using System.Net;
using System.Net.WebSockets;
using Gasho.Hub.Ws;

public sealed class WsTests
{
    [Fact]
    public void TestOriginsAsNewURLReadsTheirHost()
    {
        foreach (var (origin, want) in new Dictionary<string, string>
        {
            ["http://evil.example"] = "evil.example",
            ["http://127.0.0.1:7740"] = "127.0.0.1:7740",
            ["https://Host:443/x"] = "host",
            ["http://user@host:80"] = "host",
            ["https://[::1]:443"] = "[::1]",
            ["ftp://host:21"] = "host:21",
            ["http://gasho.local:8080/"] = "gasho.local:8080",
        })
        {
            Assert.Equal(want, ws.URLHost(origin));
        }
        foreach (var origin in (string[])["nonsense", "://host", "http://", "h t://host"])
        {
            Assert.Null(ws.URLHost(origin));
        }
    }

    // Once the server stops (Wait), a WebSocket asked for is refused with 503, and Wait still ends when the connections
    // open before it end: none is added while Wait waits.
    [Fact]
    public async Task TestNoConnectionIsTakenOnceStopping()
    {
        using var ctx = new CancellationTokenSource();
        var relay = new ws.Relay { Context = ctx.Token };
        await using var s = await TestServer.Start(relay.ServeHTTP);
        var url = new Uri(s.WS + "/ws/daemon");
        using var open = TestServer.Client();
        await open.ConnectAsync(url, CancellationToken.None);
        var waited = relay.Wait(CancellationToken.None);
        while (!relay.Stopping)
        {
            await Task.Delay(1, TestContext.Current.CancellationToken);
        }
        using var refused = TestServer.Client();
        await Assert.ThrowsAsync<WebSocketException>(() => refused.ConnectAsync(url, CancellationToken.None));
        Assert.Equal(HttpStatusCode.ServiceUnavailable, refused.HttpStatusCode);
        ctx.Cancel();
        await waited.WaitAsync(TimeSpan.FromSeconds(5), TestContext.Current.CancellationToken);
    }
}
