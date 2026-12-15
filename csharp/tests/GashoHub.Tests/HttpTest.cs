// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// A request handed to a handler without a server, and what the handler answered (Go's httptest.NewRequest and
// httptest.NewRecorder).

namespace Gasho.Hub.Tests;

using System.Net;
using System.Text;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Http.Features;

public static class httptest
{
    /// <summary>httptest.NewRequest: a request for target (a URL, or a path and query of example.com), from
    /// 192.0.2.1:1234, with body. Its answer is kept (Recorded).</summary>
    public static HttpContext NewRequest(string method, string target, string? body = null)
    {
        var c = new DefaultHttpContext();
        var r = c.Request;
        r.Method = method;
        string scheme = "http", authority = "example.com", rest = target;
        var (before, after, found) = strings.Cut(target, "://");
        if (found)
        {
            scheme = before;
            int slash = after.IndexOf('/', StringComparison.Ordinal);
            authority = slash < 0 ? after : after[..slash];
            rest = slash < 0 ? "/" : after[slash..];
        }
        r.Scheme = scheme;
        r.Host = new HostString(authority);
        c.Features.Get<IHttpRequestFeature>()!.RawTarget = rest;
        var (path, query, hasQuery) = strings.Cut(rest, "?");
        r.Path = PathString.FromUriComponent(path);
        r.QueryString = hasQuery ? new QueryString("?" + query) : QueryString.Empty;
        c.Connection.RemoteIpAddress = IPAddress.Parse("192.0.2.1");
        c.Connection.RemotePort = 1234;
        r.Body = new MemoryStream(Encoding.UTF8.GetBytes(body ?? ""));
        c.Response.Body = new MemoryStream();
        return c;
    }

    /// <summary>What a handler answered to a request of NewRequest (httptest.ResponseRecorder).</summary>
    public sealed class Recorded(HttpContext c)
    {
        public int Code => c.Response.StatusCode;

        public IHeaderDictionary Header => c.Response.Headers;

        public byte[] Body => ((MemoryStream)c.Response.Body).ToArray();

        public string Text => Encoding.UTF8.GetString(Body);

        public override string ToString() => $"{Code} {string.Join(", ", Header.Select(h => $"{h.Key}: {h.Value}"))} {Text}";
    }

    /// <summary>Has handler answer the request, and gives what it answered.</summary>
    public static async Task<Recorded> Serve(RequestDelegate handler, HttpContext c)
    {
        await handler(c);
        return new Recorded(c);
    }
}
