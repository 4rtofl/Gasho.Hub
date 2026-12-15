// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A server for a test (Go's httptest.NewServer): Kestrel as gasho-hub runs it (serve.server), on a port of 127.0.0.1.

namespace Gasho.Hub.Tests;

using System.Net;
using System.Net.WebSockets;
using Gasho.Hub.Port;
using Gasho.Hub.Serve;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Http;

public sealed class TestServer : IAsyncDisposable
{
    readonly WebApplication web;

    TestServer(WebApplication web, int port)
    {
        this.web = web;
        URL = $"http://127.0.0.1:{port}";
    }

    /// <summary>http://127.0.0.1:port.</summary>
    public string URL { get; }

    /// <summary>ws://127.0.0.1:port.</summary>
    public string WS => "ws" + URL[4..];

    public static async Task<TestServer> Start(RequestDelegate handler)
    {
        var listener = port.Listen("127.0.0.1", 0);
        int p = ((IPEndPoint)listener.LocalEndPoint!).Port;
        var web = serve.server(listener, handler);
        await web.StartAsync();
        return new TestServer(web, p);
    }

    public async ValueTask DisposeAsync()
    {
        using var cts = new CancellationTokenSource(TimeSpan.FromSeconds(5));
        await web.StopAsync(cts.Token);
        await web.DisposeAsync();
    }

    /// <summary>Opens a WebSocket to path; its HTTP status is kept when it is refused.</summary>
    public static ClientWebSocket Client()
    {
        var c = new ClientWebSocket();
        c.Options.CollectHttpResponseDetails = true;
        c.Options.KeepAliveInterval = TimeSpan.Zero;
        return c;
    }

    /// <summary>A free port of 127.0.0.1 (for a server a test starts itself).</summary>
    public static int FreePort()
    {
        using var l = port.Listen("127.0.0.1", 0);
        return ((IPEndPoint)l.LocalEndPoint!).Port;
    }
}
