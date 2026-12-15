// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// What the Go gasho-hub uses of Go's net/http, on ASP.NET Core's HttpContext.

namespace Gasho.Hub.Go;

using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Http.Features;

/// <summary>Go's net/http, where ASP.NET Core's differs.</summary>
public static class http
{
    /// <summary>http.Error: the message and a line end, as plain text, not sniffed.</summary>
    public static async Task Error(HttpContext context, string message, int code)
    {
        var w = context.Response;
        w.Headers.Remove("Content-Length");
        w.ContentType = "text/plain; charset=utf-8";
        w.Headers.XContentTypeOptions = "nosniff";
        w.StatusCode = code;
        byte[] body = utf8.Encode(message + "\n");
        w.ContentLength = body.Length;
        await w.Body.WriteAsync(body);
    }

    /// <summary>r.URL.EscapedPath(): the path as the request wrote it (its %XX left as they are), without the query.
    /// </summary>
    public static string EscapedPath(HttpRequest r)
    {
        string? target = r.HttpContext.Features.Get<IHttpRequestFeature>()?.RawTarget;
        if (string.IsNullOrEmpty(target) || target[0] != '/')
        {
            return (r.PathBase + r.Path).ToUriComponent();
        }
        int i = target.AsSpan().IndexOfAny('?', '#');
        return i < 0 ? target : target[..i];
    }

    /// <summary>Whether net/http reads the request's target (url.ParseRequestURI): in a path, each % starts an escape
    /// (two hex digits after it). The query is not checked, as url.ParseRequestURI keeps it as it came. A target that is
    /// not a path (* or a whole URL) is left to Kestrel.</summary>
    public static bool ValidTarget(HttpRequest r)
    {
        string? target = r.HttpContext.Features.Get<IHttpRequestFeature>()?.RawTarget;
        if (string.IsNullOrEmpty(target) || target[0] != '/')
        {
            return true;
        }
        int end = target.IndexOf('?');
        var path = end < 0 ? target.AsSpan() : target.AsSpan(0, end);
        for (int i = path.IndexOf('%'); i >= 0; i = path.IndexOf('%'))
        {
            if (i + 2 >= path.Length || !char.IsAsciiHexDigit(path[i + 1]) || !char.IsAsciiHexDigit(path[i + 2]))
            {
                return false;
            }
            path = path[(i + 3)..];
        }
        return true;
    }

    /// <summary>What net/http answers a request it cannot read, before any handler: 400, "400 Bad Request" as plain text,
    /// and the connection closed.</summary>
    public static async Task BadRequest(HttpContext context)
    {
        const string publicErr = "400 Bad Request";
        var w = context.Response;
        w.StatusCode = StatusCodes.Status400BadRequest;
        w.ContentType = "text/plain; charset=utf-8";
        w.Headers.Connection = "close";
        w.ContentLength = publicErr.Length;
        await w.Body.WriteAsync(utf8.Encode(publicErr));
    }

    /// <summary>Writes body (UTF-8) with its Content-Length, as net/http does for an answer written at once.</summary>
    public static async Task Write(HttpContext context, int status, string body)
    {
        var w = context.Response;
        w.StatusCode = status;
        byte[] bytes = utf8.Encode(body);
        w.ContentLength = bytes.Length;
        if (!HttpMethods.IsHead(context.Request.Method))
        {
            await w.Body.WriteAsync(bytes);
        }
    }
}
