// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package serve starts gasho-hub (`start`), as go/internal/serve: it binds the port, opens hub.db (and migrates it),
// and serves with Kestrel, in front of the application, the relay (a request to open a WebSocket), the API (/api/...,
// the application) and the files of the screen (any other path). The timers run beside it (package timers).

namespace Gasho.Hub.Serve;

using System.Net.Sockets;
using Gasho.Hub.App;
using Gasho.Hub.Auth;
using Gasho.Hub.Catalog;
using Gasho.Hub.Channel;
using Gasho.Hub.Config;
using Gasho.Hub.Db;
using Gasho.Hub.HubLog;
using Gasho.Hub.Install;
using Gasho.Hub.Latest;
using Gasho.Hub.NetAllow;
using Gasho.Hub.Port;
using Gasho.Hub.Relay;
using Gasho.Hub.SelfUpdate;
using Gasho.Hub.Service;
using Gasho.Hub.Store;
using Gasho.Hub.Timers;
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

    /// <summary>Serves until ct ends, then stops taking connections and starting timers, and waits for the requests, the
    /// WebSocket connections and the timers' runs in progress within one deadline (Laravel Go's server shutdown timeout:
    /// 20 s). A version on trial (started by an update) is confirmed once it has been up for a while with its checks
    /// passed; when it fails to start, why is kept for the version before (package selfupdate).</summary>
    public static async Task Start(CancellationToken ct, config.Config cfg, selfupdate.Setup setup)
    {
        var w = new wiring();
        var u = newUpdater(cfg, setup, w);
        u.Load();
        try
        {
            await run(ct, cfg, u, w);
        }
        // Another Gasho server on the port (the one being replaced, still running) is not a failure of this version:
        // the service tries again.
        catch (ErrPortInUse)
        {
            u.StoppedOnTrial();
            throw;
        }
        catch (Exception e)
        {
            u.RecordFailure(e.Message);
            throw;
        }
        u.StoppedOnTrial();
    }

    /// <summary>What the updater reaches once run has made it: the database to copy, and the relay.</summary>
    sealed class wiring
    {
        readonly Lock mu = new();
        db.DB? appCtx;
        relay.Hub? hub;

        internal (db.DB? AppCtx, relay.Hub? Hub) get()
        {
            lock (mu)
            {
                return (appCtx, hub);
            }
        }

        internal void set(db.DB appCtx, relay.Hub hub)
        {
            lock (mu)
            {
                (this.appCtx, this.hub) = (appCtx, hub);
            }
        }
    }

    /// <summary>The update of this Gasho server: how it was installed, and the database it copies.</summary>
    static selfupdate.Updater newUpdater(config.Config cfg, selfupdate.Setup setup, wiring w) => selfupdate.New(new selfupdate.Options
    {
        Setup = setup,
        Version = version.Version,
        Node = service.Node(),
        Releases = install.ReleasesBase(),
        DBFile = cfg.DBFile,
        CopyDB = (to, _) =>
        {
            var (appCtx, _) = w.get();
            if (appCtx is null)
            {
                throw new GoError("the database is not open yet");
            }
            app.CopyDB(appCtx, to);
        },
        InFlight = () => w.get().Hub?.InFlight() ?? 0,
        Hold = why => w.get().Hub?.Hold(why),
        Changed = () => w.get().Hub?.ServerChanged(),
        NotFollowing = ct =>
        {
            var (_, hub) = w.get();
            if (hub is null)
            {
                throw new GoError("the relay is not up yet");
            }
            return hub.DaemonsNotFollowing(ct);
        },
        HubPort = cfg.Port,
        Exit = Environment.Exit,
        Drain = selfupdate.Drain,
        Poll = selfupdate.DrainPoll,
    });

    /// <summary>For the checks of the trial (scripts/check-install.sh, check-update.sh), the version named in
    /// GASHO_HUB_FAIL_ON_START fails as it starts, so that it goes back to the one before.</summary>
    static void failOnStart()
    {
        if (os.Getenv("GASHO_HUB_FAIL_ON_START") == version.Version)
        {
            throw new GoError($"GASHO_HUB_FAIL_ON_START={version.Version}: stopped as told");
        }
    }

    /// <summary>How a version on trial checks itself before it is confirmed: it answers (any answer counts: a narrow
    /// GASHO_ALLOW_NETS answers 403 to the loopback). gasho-web, which serves the screen, has answered before.</summary>
    static async Task selfCheck(config.Config cfg)
    {
        string host = cfg.Host switch
        {
            "0.0.0.0" or "" => "127.0.0.1",
            "::" => "::1",
            var h => h,
        };
        string address = port.JoinHostPort(host, cfg.Port);
        using var timeout = new CancellationTokenSource(TimeSpan.FromSeconds(10));
        try
        {
            using var c = new TcpClient();
            try
            {
                await c.ConnectAsync(host, cfg.Port, timeout.Token);
            }
            catch (SocketException e)
            {
                throw new GoError($"dial tcp {address}: connect: {syscall.ErrorText(e)}", e);
            }
            var stream = c.GetStream();
            await stream.WriteAsync("GET /api/health HTTP/1.0\r\nHost: localhost\r\n\r\n"u8.ToArray(), timeout.Token);
            byte[] head = new byte[12];
            int got = 0;
            while (got < head.Length)
            {
                int n = await stream.ReadAsync(head.AsMemory(got), timeout.Token);
                if (n == 0)
                {
                    throw new GoError(got == 0 ? "EOF" : "unexpected EOF");
                }
                got += n;
            }
            if (!utf8.Decode(head).StartsWith("HTTP/", StringComparison.Ordinal))
            {
                throw new GoError("not an HTTP answer");
            }
        }
        catch (OperationCanceledException)
        {
            throw new GoError("/api/health に答えませんでした：時間切れ");
        }
        catch (Exception e) when (e is GoError or IOException or SocketException)
        {
            throw new GoError($"/api/health に答えませんでした：{(e is GoError ? e.Message : syscall.ErrorText(e))}", e);
        }
    }

    /// <summary>Go's serve: everything Start does, from the port to the stop.</summary>
    static async Task run(CancellationToken ct, config.Config cfg, selfupdate.Updater u, wiring w)
    {
        failOnStart();
        var allowNets = netallow.ParseNets(cfg.AllowNets);
        var allow = netallow.New(allowNets);
        // Taking over from a version that serves the screen itself, with no gasho-web to serve it: back at once, its
        // port left as it is.
        u.NotReadyForWeb();
        // Before the database: another Gasho server on the port is not a failure of this version.
        var listener = Bind(cfg.Host, cfg.Port);
        bool listening = false;
        try
        {
            string address = listener.LocalEndPoint?.ToString() ?? "";
            // gasho-web serves the screen: started once this Gasho server has its port (the version before, which served
            // it on gasho-web's port, has ended), on trial or after a version that serves the screen went back to this
            // one (StartsWeb). On trial, this version is confirmed only once gasho-web answers.
            var webReady = new TaskCompletionSource<Exception?>(TaskCreationOptions.RunContinuationsAsynchronously);
            if (u.ManagesWeb() && !u.StartsWeb())
            {
                // gasho-web starts by itself, as a service: said only, when it does not answer.
                webReady.SetResult(null);
                _ = Task.Run(async () =>
                {
                    if (!await u.WebAnswers(CancellationToken.None))
                    {
                        hublog.Log("gasho-web does not answer on its port; start it with: gasho-web service install");
                    }
                });
            }
            else if (u.ManagesWeb())
            {
                _ = Task.Run(async () =>
                {
                    // Not ended by a stop of this version: a stop on trial is not a failure.
                    Exception? err = null;
                    try
                    {
                        await u.EnsureWeb(CancellationToken.None);
                    }
                    catch (Exception e)
                    {
                        err = e;
                        hublog.Log($"gasho-web: {e.Message}");
                        if (u.OnTrial())
                        {
                            Environment.Exit(1);
                        }
                    }
                    webReady.SetResult(err);
                });
            }
            else
            {
                webReady.SetResult(null);
            }
            using var application = app.New(cfg.DBFile);
            app.Migrate(application);
            var appCtx = application.DB;
            // The channel `gasho-hub install` left (GASHO_HUB_CHANNEL, as /hub/stable/install.sh sets it).
            try
            {
                if (channel.TakePending(appCtx, cfg.DBFile) is { } ch)
                {
                    hublog.Log($"release channel: {ch}, as gasho-hub install was told");
                }
            }
            catch (GoError e)
            {
                hublog.Log($"release channel: {e.Message}");
            }
            // Old rows are forgotten as the server starts, and every hour after (Timers). They may wait: on a full disk,
            // the Gasho server starts all the same.
            try
            {
                store.Prune(appCtx, auth.NowMs());
            }
            catch (GoError e)
            {
                hublog.Log($"hub.db: cannot forget old rows: {fmt.V(e)}");
            }
            long devices = db.SelectOne<long>(appCtx, "SELECT count(*) FROM devices");
            var f = features.New(appCtx, cfg.PluginsDir, cfg.PluginCacheDir, u);

            // The WebSocket connections end when the server stops.
            using var relayStop = new CancellationTokenSource();
            var hub = relay.New(appCtx, f.sources());
            w.set(appCtx, hub);
            f.start(relayStop.Token, appCtx, hub);
            app.OnDevices(new app.DeviceEvents { Revoked = hub.DeviceRevoked, Renamed = hub.DeviceRenamed });
            app.AllowOrigins(cfg.Origins);
            var relayServer = new ws.Relay { Serve = hub.Serve, Context = relayStop.Token, Permits = cfg.Origins.Permits };
            var handler = Allow(allow, Staging(cfg.Staging, new hubIdle(hub),
                Handler(application.ServeHTTP, relayServer.ServeHTTP, screen(appCtx, hub, f.files(appCtx, cfg.Origins.WebPort), cfg.Origins))));
            listening = true;
            var web = server(listener, handler);
            // The timers' runs reach the database through the application's, not through a request's.
            var running = timers.Start(appCtx, hublog.Slog(), [
                .. Timers(),
                // Read once as the relay started (f.start); again every interval from now.
                new timers.Timer { Name = "catalog", Every = catalog.ReadEvery, Run = (_, rct) => f.catalog.Read(0, rct) },
                new timers.Timer { Name = "latest", Every = latest.Interval, Run = (ctx, rct) => f.latest?.CheckNow(ctx, false, rct) ?? Task.CompletedTask },
            ]);

            hublog.Log($"gasho-hub {version.Version} listening on {address} (db: {cfg.DBFile})");
            if (cfg.Staging)
            {
                hublog.Log("staging stage (GASHO_STAGING=1): GET /staging/idle tells when a person last did something");
            }
            hublog.Log($"allowed networks: {string.Join(", ", allowNets)}");
            hublog.Log($"allowed screens: gasho-web on port {cfg.Origins.WebPort}{string.Join(", ", ["", .. cfg.Origins.Extra ?? []])}");
            if (devices == 0)
            {
                hublog.Log("no devices are registered yet; run \"gasho-hub pair\" to get a code");
            }
            using var trialStop = new CancellationTokenSource();
            if (u.OnTrial())
            {
                // Confirmed once up for a while with its checks passed; else it ends, and its next start goes back.
                long trialMs = selfupdate.TrialMsFromEnv();
                hublog.Log($"on trial: confirmed in {trialMs / 1000} s if all is well");
                _ = Task.Run(async () =>
                {
                    try
                    {
                        await Task.Delay(TimeSpan.FromMilliseconds(trialMs), trialStop.Token);
                    }
                    catch (OperationCanceledException)
                    {
                        return;
                    }
                    if (await webReady.Task is not null)
                    {
                        return;
                    }
                    try
                    {
                        await selfCheck(cfg);
                    }
                    catch (GoError e)
                    {
                        hublog.Log($"stopped: {e.Message}");
                        u.RecordFailure(e.Message);
                        Environment.Exit(1);
                    }
                    u.Confirm();
                });
            }
            else
            {
                u.Prune();
            }
            try
            {
                await web.StartAsync(CancellationToken.None);
            }
            catch
            {
                await running.Stop(CancellationToken.None);
                throw;
            }
            try
            {
                await Task.Delay(Timeout.Infinite, ct);
            }
            catch (OperationCanceledException)
            {
            }
            trialStop.Cancel();
            await stop(web, () =>
            {
                hub.Stop();
                relayStop.Cancel();
            }, relayServer, running);
        }
        finally
        {
            if (!listening)
            {
                listener.Dispose();
            }
        }
    }

    /// <summary>Kestrel on the socket Bind took, answering every request with handler: no Server header, the request's
    /// headers within 10 s (net/http's ReadHeaderTimeout), no limit of a body (net/http has none), a target net/http
    /// cannot read answered with 400 before handler (http.ValidTarget). WebSockets are accepted by package websocket
    /// itself, on the connection Kestrel upgrades.</summary>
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
        // A target net/http cannot read is answered before any handler, as net/http answers it.
        web.Run(context => http.ValidTarget(context.Request) ? handler(context) : http.BadRequest(context));
        return web;
    }

    /// <summary>Stops taking connections, ends the WebSocket connections, and waits for the requests, the connections
    /// and the timers' runs within shutdownTimeout.</summary>
    static async Task stop(WebApplication web, Action stopRelay, ws.Relay relay, timers.Running running)
    {
        hublog.Log($"stopping (waiting up to {(int)shutdownTimeout.TotalSeconds}s)");
        using var deadline = new CancellationTokenSource(shutdownTimeout);
        Exception? requests = null, connections = null, runs = null;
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
                stopRelay();
                try
                {
                    await relay.Wait(deadline.Token);
                }
                catch (OperationCanceledException e)
                {
                    connections = e;
                }
            }),
            Task.Run(async () =>
            {
                try
                {
                    await running.Stop(deadline.Token);
                }
                catch (timers.ErrShutdown e)
                {
                    runs = e;
                }
            }));
        await web.DisposeAsync();
        if (requests is not null || connections is not null || runs is not null)
        {
            hublog.Log($"stopped with work still in progress (requests: {fmt.V(requests)}, connections: {fmt.V(connections)}, timers: {fmt.V(runs)})");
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
