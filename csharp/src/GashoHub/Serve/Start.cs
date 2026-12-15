// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package serve starts gasho-hub (`start`), as go/internal/serve: it binds the port, opens hub.db (and migrates it),
// and serves with Kestrel the relay (a request to open a WebSocket), the API (/api/..., the application) and the
// files of the screen (any other path). The timers run beside it (package timers).
//
// What starts the server and says which part answers a request is here already (4rtofl/Gasho.Hub#205): Start serves
// the API, the relay holding each connection (package relay is 4rtofl/Gasho.Hub#208's) and the files. The rest
// (the updater, the limits of who may connect, the staging stage, the timers, the plugins) is put together by
// 4rtofl/Gasho.Hub#216.

namespace Gasho.Hub.Serve;

using System.Net.Sockets;
using Gasho.Hub.App;
using Gasho.Hub.Auth;
using Gasho.Hub.Config;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.HubLog;
using Gasho.Hub.Port;
using Gasho.Hub.Store;
using Gasho.Hub.Version;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Builder;
using Microsoft.AspNetCore.Hosting;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.DependencyInjection;

public static partial class serve
{
    /// <summary>How long a stop waits for the requests, the WebSocket connections and the timers' runs in progress:
    /// Laravel Go's server shutdown timeout, 20 s.</summary>
    static readonly TimeSpan shutdownTimeout = TimeSpan.FromSeconds(20);

    /// <summary>The error of a port another program listens on (another Gasho server, the one being replaced and still
    /// running), said with the port and the host. It is not a failure of a version on trial: the service tries again.
    /// </summary>
    public class ErrPortInUse(string message) : GoError(message);

    /// <summary>Serves until ct ends, then stops taking connections, and waits for the requests and the WebSocket
    /// connections in progress within one deadline (20 s).</summary>
    public static async Task Start(CancellationToken ct, config.Config cfg)
    {
        // Before the database: another Gasho server on the port is not a failure of this version.
        var listener = Bind(cfg.Host, cfg.Port);
        string address = listener.LocalEndPoint?.ToString() ?? "";
        using var application = app.New(cfg.DBFile);
        app.Migrate(application);
        var appCtx = application.DB;
        // Old rows are forgotten as the server starts. They may wait: on a full disk, the Gasho server starts all the
        // same.
        try
        {
            store.Prune(appCtx, auth.NowMs());
        }
        catch (GoError e)
        {
            hublog.Log($"hub.db: cannot forget old rows: {fmt.V(e)}");
        }
        long devices = db.SelectOne<long>(appCtx, "SELECT count(*) FROM devices");

        // The WebSocket connections end when the server stops.
        using var relayStop = new CancellationTokenSource();
        app.AllowOrigins(cfg.Origins);
        var policy = cfg.Origins;
        var relay = new ws.Relay { Context = relayStop.Token, Permits = policy.Permits };
        var screen = new files.Files { WebPort = cfg.Origins.WebPort };
        var web = server(listener, Handler(application.ServeHTTP, relay.ServeHTTP, screen.ServeHTTP));

        hublog.Log($"gasho-hub {version.Version} listening on {address} (db: {cfg.DBFile})");
        if (cfg.Staging)
        {
            hublog.Log("staging stage (GASHO_STAGING=1): GET /staging/idle tells when a person last did something");
        }
        hublog.Log($"allowed screens: gasho-web on port {cfg.Origins.WebPort}{string.Join(", ", ["", .. cfg.Origins.Extra ?? []])}");
        if (devices == 0)
        {
            hublog.Log("no devices are registered yet; run \"gasho-hub pair\" to get a code");
        }
        await web.StartAsync(CancellationToken.None);
        try
        {
            await Task.Delay(Timeout.Infinite, ct);
        }
        catch (OperationCanceledException)
        {
        }
        await stop(web, relayStop, relay);
    }

    /// <summary>Kestrel on the socket Bind took, answering every request with handler: no Server header, the request's
    /// headers within 10 s (net/http's ReadHeaderTimeout), no limit of a body (net/http has none), WebSockets without
    /// keep-alive pings (coder/websocket sends none).</summary>
    internal static WebApplication server(Socket listener, RequestDelegate handler)
    {
        var builder = WebApplication.CreateEmptyBuilder(new WebApplicationOptions());
        builder.WebHost.UseKestrelCore().ConfigureKestrel(o =>
        {
            o.AddServerHeader = false;
            o.Limits.RequestHeadersTimeout = TimeSpan.FromSeconds(10);
            o.Limits.MaxRequestBodySize = null;
            o.Limits.KeepAliveTimeout = TimeSpan.FromMinutes(10);
            // Kestrel takes the socket over (it closes it as it stops), so this one lets it go.
            o.ListenHandle((ulong)listener.SafeHandle.DangerousGetHandle());
            listener.SafeHandle.SetHandleAsInvalid();
        });
        builder.Services.Configure<Microsoft.Extensions.Hosting.HostOptions>(o => o.ShutdownTimeout = shutdownTimeout);
        var web = builder.Build();
        web.UseWebSockets(new WebSocketOptions { KeepAliveInterval = TimeSpan.Zero });
        web.Run(handler);
        return web;
    }

    /// <summary>Stops taking connections, ends the WebSocket connections, and waits for the requests and the
    /// connections within shutdownTimeout.</summary>
    static async Task stop(WebApplication web, CancellationTokenSource relayStop, ws.Relay relay)
    {
        hublog.Log($"stopping (waiting up to {(int)shutdownTimeout.TotalSeconds}s)");
        using var deadline = new CancellationTokenSource(shutdownTimeout);
        Exception? requests = null, connections = null;
        await Task.WhenAll(
            Task.Run(async () =>
            {
                try
                {
                    await web.StopAsync(deadline.Token);
                }
                catch (Exception e) when (e is OperationCanceledException or IOException)
                {
                    requests = e;
                }
            }),
            Task.Run(async () =>
            {
                relayStop.Cancel();
                try
                {
                    await relay.Wait(deadline.Token);
                }
                catch (OperationCanceledException e)
                {
                    connections = e;
                }
            }));
        await web.DisposeAsync();
        if (requests is not null || connections is not null)
        {
            hublog.Log($"stopped with work still in progress (requests: {fmt.V(requests)}, connections: {fmt.V(connections)})");
        }
        else
        {
            hublog.Log("stopped");
        }
    }

    /// <summary>Listens on host:port, unless another program has it, said as such (ErrPortInUse): one answers there (on
    /// macOS, listening alone would not tell one that has the port for IPv4 alone; package port), or it cannot be
    /// listened on.</summary>
    public static Socket Bind(string host, int p)
    {
        try
        {
            return port.Listen(host, p);
        }
        catch (port.ErrInUse)
        {
            throw new ErrPortInUse($"port {p} on {host} is in use (another Gasho server?); trying again later");
        }
        catch (SocketException e)
        {
            throw new GoError($"{port.JoinHostPort(host, p)}: {e.Message}", e);
        }
    }

    /// <summary>Says which part answers a request: the relay for a request to open a WebSocket, the application for
    /// /api/, and the files of the screen for any other path.</summary>
    public static RequestDelegate Handler(RequestDelegate api, RequestDelegate relay, RequestDelegate screen) => context =>
    {
        var r = context.Request;
        if (r.Headers.ContainsKey("Upgrade"))
        {
            return relay(context);
        }
        if (http.EscapedPath(r).StartsWith("/api/", StringComparison.Ordinal))
        {
            return api(context);
        }
        return screen(context);
    };
}
