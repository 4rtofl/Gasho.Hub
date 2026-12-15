// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/serve/allow_test.go.

namespace Gasho.Hub.Tests.Serve;

using System.Net;
using Gasho.Hub.HubSelf;
using Gasho.Hub.Json;
using Gasho.Hub.NetAllow;
using Gasho.Hub.Serve;
using Gasho.Hub.Version;
using Microsoft.AspNetCore.Http;

public sealed class AllowTests
{
    static readonly RequestDelegate noContent = c =>
    {
        c.Response.StatusCode = 204;
        return Task.CompletedTask;
    };

    /// <summary>A request from remote (an address and a port, or not one), answered by h.</summary>
    static Task<httptest.Recorded> from(RequestDelegate h, string remote, string method = "GET", string path = "/api/health", string mark = "")
    {
        var c = httptest.NewRequest(method, path);
        c.Connection.RemoteIpAddress = IPEndPoint.TryParse(remote, out var ep) && remote.Contains(':') ? ep.Address : null;
        if (mark != "")
        {
            c.Request.Headers[hubself.Header] = mark;
        }
        return httptest.Serve(h, c);
    }

    // An address not in GASHO_ALLOW_NETS gets 403 "forbidden" before any part of gasho-hub sees the request; the LAN (the
    // default) and an IPv4 address mapped into IPv6 pass.
    [Fact]
    public async Task TestOnlyTheAllowedNetworksMayConnect()
    {
        var list = netallow.New(netallow.ParseNets(""));
        var h = serve.Allow(list, noContent);
        foreach (var (remote, want) in new (string, int)[]
        {
            ("127.0.0.1:5000", 204),
            ("[::ffff:192.168.1.5]:80", 204),
            ("[fe80::1]:80", 204),
            ("8.8.8.8:5000", 403),
            ("[2001:db8::1]:80", 403),
            ("nonsense", 403),
        })
        {
            var w = await from(h, remote);
            Assert.True(w.Code == want && (want != 403 || w.Text == "forbidden"), $"{remote}: {w}");
        }
    }

    // This Gasho server asking itself, with its mark, through the URL gasho-web tells of is answered "self": true from any
    // address (a relay may be one not allowed); without the mark, or with another, as before. The mark is not answered.
    [Fact]
    public async Task TestThisGashoServerIsToldItIsItselfOnlyWithItsMark()
    {
        var list = netallow.New(netallow.ParseNets("tailscale"));
        var h = serve.Allow(list, noContent);
        Task<httptest.Recorded> ask(string method, string path, string mark) => from(h, "8.8.8.8:5000", method, path, mark);
        var w = await ask("GET", "/api/health", hubself.Mark());
        var said = json.Unmarshal(w.Text) as Dictionary<string, object?>;
        Assert.True(w.Code == 200 && said is not null && said["self"] is true && (string?)said["version"] == version.Version, w.ToString());
        Assert.True(!w.Text.Contains(hubself.Mark(), StringComparison.Ordinal) && w.Header.CacheControl == "no-store", w.ToString());
        string other = new('0', hubself.Mark().Length);
        foreach (var (method, path, mark) in new (string, string, string)[]
        {
            ("GET", "/api/health", ""),
            ("GET", "/api/health", other),
            ("GET", "/api/health", hubself.Mark()[..10]),
            ("POST", "/api/health", hubself.Mark()),
            ("GET", "/api/me", hubself.Mark()),
        })
        {
            var got = await ask(method, path, mark);
            Assert.True(got.Code == 403 && got.Text == "forbidden", $"{method} {path} {mark}: {got}");
        }
    }
}
