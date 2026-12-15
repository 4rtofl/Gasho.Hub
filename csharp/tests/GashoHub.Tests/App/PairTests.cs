// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/app/pair_test.go.

namespace Gasho.Hub.Tests.App;

using System.Net;
using Gasho.Hub.App;
using Gasho.Hub.Auth;
using Gasho.Hub.Db;
using Gasho.Hub.Store;

[Collection(AppCollection.Name)]
public sealed class PairTests : IDisposable
{
    readonly T t = new();
    readonly List<Action> cleanup = [];

    public void Dispose()
    {
        foreach (var undo in Enumerable.Reverse(cleanup))
        {
            undo();
        }
        t.Dispose();
    }

    /// <summary>An application on a new hub.db, with a limit of wrong codes of its own; its database.</summary>
    internal static (app.App App, db.DB Ctx) pairApp(T t, List<Action> cleanup)
    {
        var a = app.New(Path.Combine(t.TempDir(), "hub.db"));
        cleanup.Add(a.Dispose);
        app.Migrate(a);
        var limiter = app.pairLimiter;
        app.pairLimiter = auth.NewRateLimiter(10, 10 * 60_000);
        cleanup.Add(() => app.pairLimiter = limiter);
        return (a, a.DB);
    }

    static Task<httptest.Recorded> postPair(app.App a, string body, Dictionary<string, string> headers)
    {
        var c = httptest.NewRequest("POST", "http://127.0.0.1:7740/api/pair", body);
        c.Connection.RemoteIpAddress = IPAddress.Parse("192.0.2.7");
        c.Connection.RemotePort = 50000;
        c.Request.Headers.ContentType = "application/json";
        foreach (var (k, v) in headers)
        {
            c.Request.Headers[k] = v;
        }
        return httptest.Serve(a.ServeHTTP, c);
    }

    // The device cookie is Secure behind an HTTPS proxy (X-Forwarded-Proto: https, from any proxy), and not otherwise.
    [Theory]
    [InlineData("", false)]
    [InlineData("http", false)]
    [InlineData("https", true)]
    [InlineData("HTTPS", true)]
    public async Task TestTheCookieIsSecureBehindAnHTTPSProxy(string proto, bool secure)
    {
        var (h, ctx) = pairApp(t, cleanup);
        var code = store.CreatePairingCode(ctx, "cli", auth.NowMs());
        var headers = new Dictionary<string, string>();
        if (proto != "")
        {
            headers["X-Forwarded-Proto"] = proto;
        }
        var w = await postPair(h, $$"""{"code":"{{code.Code}}","kind":"browser","name":"iPhone"}""", headers);
        string cookie = w.Header.SetCookie.ToString();
        Assert.True(w.Code == 201 && cookie.EndsWith("; Secure", StringComparison.Ordinal) == secure, $"X-Forwarded-Proto {proto}: {w}");
    }

    // Wrong codes are counted by the socket's address: an X-Forwarded-For of its own on each try changes nothing.
    [Fact]
    public async Task TestTheLimitIsNotLedByXForwardedFor()
    {
        var (h, _) = pairApp(t, cleanup);
        for (int i = 0; i < 10; i++)
        {
            var w = await postPair(h, """{"code":"AAAA-AAAA","kind":"browser","name":"x"}""", new() { ["X-Forwarded-For"] = "198.51.100." + (char)('1' + i) });
            Assert.True(w.Code == 400, $"try {i}: {w}");
        }
        var last = await postPair(h, """{"code":"AAAA-AAAA","kind":"browser","name":"x"}""", new() { ["X-Forwarded-For"] = "203.0.113.9" });
        Assert.True(last.Code == 429 && last.Text.Contains("too many attempts; wait a few minutes", StringComparison.Ordinal), $"the 11th: {last}");
    }
}
