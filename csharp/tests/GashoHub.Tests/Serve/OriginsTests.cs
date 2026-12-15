// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/serve/origins_test.go.

namespace Gasho.Hub.Tests.Serve;

using System.Net.WebSockets;
using Gasho.Hub.App;
using Gasho.Hub.Auth;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.Json;
using Gasho.Hub.Origins;
using Gasho.Hub.Serve;
using Gasho.Hub.Store;
using Gasho.Hub.Version;
using Gasho.Hub.Ws;
using Microsoft.AspNetCore.Http;

// app.AllowOrigins is the process's: these tests do not run beside others that set it.
[Collection(EnvCollection.Name)]
public sealed class OriginsTests : IDisposable
{
    readonly T t = new();

    public void Dispose()
    {
        app.AllowOrigins(new origins.Policy());
        t.Dispose();
    }

    /// <summary>webPort is gasho-web's port in these tests: the screen is served there, gasho-hub on the test server's
    /// port.</summary>
    const int webPort = 17740;

    /// <summary>gasho-hub as start serves it with gasho-web on webPort and one origin added: the API, the relay, the
    /// plugins' files (one plugin, "p") and the media (a stand-in that answers "media").</summary>
    async Task<(TestServer S, db.DB Ctx)> screenOnAnotherPort()
    {
        string dir = t.TempDir();
        string plugin = Path.Combine(dir, "plugin", "web.js");
        Directory.CreateDirectory(Path.GetDirectoryName(plugin)!);
        File.WriteAllText(plugin, "export default 1");
        var a = app.New(Path.Combine(dir, "data", "hub.db"));
        cleanups.Add(a.Dispose);
        app.Migrate(a);
        var ctx = a.DB;
        var policy = new origins.Policy { WebPort = webPort, Extra = ["https://gasho.example:8443"] };
        app.AllowOrigins(policy);
        var f = new files.Files
        {
            WebPort = webPort,
            Registered = r => serve.registeredBrowser(ctx, r),
            PluginFile = (id, _, rel) => id == "p" && rel == "web.js" ? plugin : null,
        };
        RequestDelegate screen = async c =>
        {
            if (c.Request.Path.Value!.StartsWith("/media/", StringComparison.Ordinal))
            {
                if (!serve.registeredBrowser(ctx, c.Request))
                {
                    c.Response.StatusCode = StatusCodes.Status401Unauthorized;
                    return;
                }
                await c.Response.WriteAsync("media");
                return;
            }
            await f.ServeHTTP(c);
        };
        var s = await TestServer.Start(serve.Handler(a.ServeHTTP, new ws.Relay { Permits = policy.Permits }.ServeHTTP, serve.Shared(screen, policy)));
        cleanups.Add(() => s.DisposeAsync().AsTask().GetAwaiter().GetResult());
        return (s, ctx);
    }

    readonly List<Action> cleanups = [];

    /// <summary>Registers a browser from a page of origin, and gives its cookie. A page of another origin gets the CORS
    /// headers; gasho-hub's own does not.</summary>
    static async Task<string> pairFrom(TestServer s, db.DB ctx, string origin)
    {
        var code = store.CreatePairingCode(ctx, "cli", auth.NowMs());
        var res = await serveT.ask("POST", s.URL + "/api/pair", new() { ["Content-Type"] = "application/json", ["Origin"] = origin },
            "{\"kind\":\"browser\",\"name\":\"web\",\"code\":\"" + code.Code + "\"}");
        string cors = origin == s.URL ? "" : origin;
        Assert.True(res.Status == 201 && res.Header("Access-Control-Allow-Origin") == cors && (cors != "") == (res.Header("Access-Control-Allow-Credentials") == "true"),
            $"pair from {origin}: {res}");
        // SameSite=Strict is by site (the host name), not by port: a page of gasho-web, of the same host name, sends it.
        string cookie = res.Header("Set-Cookie");
        Assert.True(cookie.Contains("SameSite=Strict", StringComparison.Ordinal) && cookie.Contains("HttpOnly", StringComparison.Ordinal) && cookie.Contains("Path=/", StringComparison.Ordinal),
            $"cookie: {cookie}");
        return cookie.Split(';')[0];
    }

    static async Task closed(ClientWebSocket? conn)
    {
        Assert.NotNull(conn);
        await conn.CloseAsync(WebSocketCloseStatus.NormalClosure, "", TestContext.Current.CancellationToken);
        conn.Dispose();
    }

    [Fact]
    public async Task TestAScreenOnAnotherPortOfTheSameHostLogsInAndUsesTheAPIAndTheRelay()
    {
        try
        {
            var (s, ctx) = await screenOnAnotherPort();
            string webOrigin = "http://127.0.0.1:" + "17740";
            string cookie = await pairFrom(s, ctx, webOrigin);

            // The preflight of a change with credentials.
            var pre = await serveT.ask("OPTIONS", s.URL + "/api/devices", new()
            {
                ["Origin"] = webOrigin, ["Access-Control-Request-Method"] = "PATCH", ["Access-Control-Request-Headers"] = "content-type",
            });
            Assert.True(pre.Status / 100 == 2 && pre.Header("Access-Control-Allow-Origin") == webOrigin
                && pre.Header("Access-Control-Allow-Credentials") == "true" && pre.Header("Access-Control-Allow-Methods").Contains("PATCH", StringComparison.Ordinal), $"preflight: {pre}");

            var me = await serveT.ask("GET", s.URL + "/api/me", new() { ["Origin"] = webOrigin, ["Cookie"] = cookie });
            Assert.True(me.Status == 200 && me.Header("Access-Control-Allow-Origin") == webOrigin && me.Header("Access-Control-Allow-Credentials") == "true"
                && string.Join(",", me.Values("Vary")).Contains("Origin", StringComparison.Ordinal), $"/api/me: {me}");
            // A change from gasho-web's page is let through as one from gasho-hub's own (checkSameOrigin).
            var res = await serveT.ask("POST", s.URL + "/api/pairing-codes", new() { ["Origin"] = webOrigin, ["Cookie"] = cookie, ["Content-Type"] = "application/json" }, "{}");
            Assert.True(res.Status == 201, $"/api/pairing-codes: {res.Status}");

            var (conn, status) = await serveT.dial(s.URL + "/ws/client", new() { ["Origin"] = webOrigin, ["Cookie"] = cookie });
            Assert.True(conn is not null, $"/ws/client: {status}");
            await closed(conn);

            foreach (string path in (string[])["/plugins/p/h/web.js", "/media/s1/a.png"])
            {
                var got = await serveT.ask("GET", s.URL + path, new() { ["Origin"] = webOrigin, ["Cookie"] = cookie });
                Assert.True(got.Status == 200 && got.Header("Access-Control-Allow-Origin") == webOrigin && got.Header("Access-Control-Allow-Credentials") == "true", $"{path}: {got}");
            }
            // The origin added in hub.env, as gasho-web's.
            string added = "https://gasho.example:8443";
            var a = await serveT.ask("GET", s.URL + "/api/me", new() { ["Origin"] = added, ["Cookie"] = cookie });
            Assert.True(a.Status == 200 && a.Header("Access-Control-Allow-Origin") == added, $"added origin: {a}");
        }
        finally
        {
            cleanups.ForEach(c => c());
        }
    }

    [Fact]
    public async Task TestAPageOfAnOriginNotAllowedIsRefusedWithCredentials()
    {
        try
        {
            var (s, ctx) = await screenOnAnotherPort();
            string cookie = await pairFrom(s, ctx, "http://127.0.0.1:17740");
            foreach (string origin in (string[])[
                "http://evil.example",
                "http://127.0.0.1:8080", // another port of the same host
                "http://localhost:17740", // gasho-web's port of another host name
                "https://gasho.example:8444", // not the one added
                "null",
            ])
            {
                foreach (string path in (string[])["/api/me", "/plugins/p/h/web.js", "/media/s1/a.png"])
                {
                    var a = await serveT.ask("GET", s.URL + path, new() { ["Origin"] = origin, ["Cookie"] = cookie });
                    Assert.True(a.Status == 403 && a.Header("Access-Control-Allow-Origin") == "", $"{path} from {origin}: {a}");
                }
                // Without credentials it is answered, but without the CORS headers: the browser does not let the page read
                // it.
                var health = await serveT.ask("GET", s.URL + "/api/health", new() { ["Origin"] = origin });
                Assert.True(health.Status == 200 && health.Header("Access-Control-Allow-Origin") == "", $"/api/health from {origin}: {health}");
                var pre = await serveT.ask("OPTIONS", s.URL + "/api/me", new() { ["Origin"] = origin, ["Access-Control-Request-Method"] = "GET" });
                Assert.True(pre.Header("Access-Control-Allow-Origin") == "", $"preflight from {origin}: {pre}");
                var (conn, status) = await serveT.dial(s.URL + "/ws/client", new() { ["Origin"] = origin, ["Cookie"] = cookie });
                Assert.True(conn is null && status == 403, $"/ws/client from {origin}: {status}");
            }
            // /ws/daemon does not look at Origin, as before.
            var (daemon, daemonStatus) = await serveT.dial(s.URL + "/ws/daemon", new() { ["Origin"] = "http://evil.example" });
            Assert.True(daemon is not null, $"/ws/daemon: {daemonStatus}");
            await closed(daemon);
        }
        finally
        {
            cleanups.ForEach(c => c());
        }
    }

    // What is served now keeps working: gasho-hub's own screen (its own origin), the Vite dev server's proxy
    // (GASHO_HUB_DEV: it passes the page's Host and Origin on, both the dev server's), and the E2E tests (the built
    // screen served by gasho-hub itself).
    [Fact]
    public async Task TestTheScreensServedNowKeepWorking()
    {
        try
        {
            var (s, ctx) = await screenOnAnotherPort();
            string own = s.URL;
            string cookie = await pairFrom(s, ctx, own);
            var vite = new Dictionary<string, string> { ["Host"] = "localhost:5173", ["Origin"] = "http://localhost:5173", ["Cookie"] = cookie };
            foreach (var headers in new[] { new Dictionary<string, string> { ["Origin"] = own, ["Cookie"] = cookie }, vite })
            {
                foreach (string path in (string[])["/api/me", "/plugins/p/h/web.js"])
                {
                    var a = await serveT.ask("GET", s.URL + path, headers);
                    Assert.True(a.Status == 200 && a.Header("Access-Control-Allow-Origin") == "", $"{path} ({string.Join(", ", headers)}): {a}");
                }
                var (conn, status) = await serveT.dial(s.URL + "/ws/client", headers);
                Assert.True(conn is not null, $"/ws/client ({string.Join(", ", headers)}): {status}");
                await closed(conn);
            }
            // The screen's own files are not shared with other origins.
            var root = await serveT.ask("GET", s.URL + "/", new() { ["Origin"] = "http://127.0.0.1:17740" });
            Assert.True(root.Status == 200 && root.Header("Access-Control-Allow-Origin") == "", $"/: {root}");
        }
        finally
        {
            cleanups.ForEach(c => c());
        }
    }

    [Fact]
    public async Task TestHealthAnswersTheProtocol()
    {
        try
        {
            var (s, ctx) = await screenOnAnotherPort();
            var a = await serveT.ask("GET", s.URL + "/api/health");
            var health = json.Unmarshal(a.Body) as Dictionary<string, object?>;
            Assert.True(health is not null && health["ok"] is true && (string?)health["version"] == version.Version && health.GetValueOrDefault("protocol") is double p && p == version.Protocol, a.Body);
            // The release channel, for gasho-web: Beta while none is set.
            string want = "{\"ok\":true,\"version\":\"" + version.Version + "\",\"protocol\":1,\"channel\":\"beta\"}";
            Assert.Equal(want, a.Body.Trim());
            channel.Set(ctx, channel.Stable);
            a = await serveT.ask("GET", s.URL + "/api/health");
            Assert.True(a.Body.Trim().EndsWith("\"channel\":\"stable\"}", StringComparison.Ordinal), $"stable: {a.Body}");
        }
        finally
        {
            cleanups.ForEach(c => c());
        }
    }
}
