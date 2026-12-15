// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package files serves what gasho-hub serves beside /api/ and the WebSocket relay, as go/internal/files: the installed
// plugins' files (/plugins/), to registered browsers only, with the part a Range asks for. It served the screen too,
// until gasho-web took it over (4rtofl/Gasho.Epic#4): a browser that opens gasho-hub now is shown where gasho-web is.
//
// The page that shows the way to gasho-web, and the 404s, are here already (4rtofl/Gasho.Hub#205); the plugins' files
// are 4rtofl/Gasho.Hub#211's.

namespace Gasho.Hub.Files;

using Gasho.Hub.Auth;
using Microsoft.AspNetCore.Http;

public static class files
{
    /// <summary>Serves the plugins' files, and shows the way to gasho-web.</summary>
    public sealed class Files
    {
        /// <summary>gasho-web's port, on the host name the browser opened gasho-hub with.</summary>
        public int WebPort { get; set; }

        /// <summary>Whether a request comes from a registered browser (its cookie): the installed plugins' files are for
        /// those only. Null: none is.</summary>
        public Func<HttpRequest, bool>? Registered { get; set; }

        /// <summary>A file of a version of a plugin (id, hash, the file relative to its folder), to serve: null when
        /// there is no such file. Null: none is.</summary>
        public Func<string, string, string, string?>? PluginFile { get; set; }

        /// <summary>Serves the file of the request's path.</summary>
        public Task ServeHTTP(HttpContext context)
        {
            string pathname = http.EscapedPath(context.Request);
            if (pathname.StartsWith("/plugins/", StringComparison.Ordinal))
            {
                return servePlugin(context, pathname);
            }
            // The media of sessions are for registered browsers only; they are package media's (4rtofl/Gasho.Hub#210).
            if (pathname.StartsWith("/media/", StringComparison.Ordinal))
            {
                return Text(context, StatusCodes.Status404NotFound, "not found");
            }
            return moved(context);
        }

        /// <summary>Serves a plugin's file, to registered browsers: /plugins/&lt;id&gt;/&lt;hash&gt;/&lt;file&gt;.</summary>
        Task servePlugin(HttpContext context, string pathname) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

        /// <summary>What a browser that opens gasho-hub is shown: a page with a link to gasho-web, on the host name it
        /// opened gasho-hub with. Not a redirect: while gasho-web is stopped, a browser would go back and forth. A path of
        /// a file (with an extension: the screen's assets, asked for by a page of before) is 404.</summary>
        async Task moved(HttpContext context)
        {
            var r = context.Request;
            if (!HttpMethods.IsGet(r.Method) && !HttpMethods.IsHead(r.Method))
            {
                await Text(context, StatusCodes.Status405MethodNotAllowed, "method not allowed");
                return;
            }
            if (pathBase(r.Path.Value ?? "/").Contains('.', StringComparison.Ordinal))
            {
                await Text(context, StatusCodes.Status404NotFound, "not found");
                return;
            }
            string host = r.Host.Value ?? "";
            if (splitHost(host) is { } h)
            {
                host = h;
            }
            string scheme = r.IsHttps ? "https" : "http";
            string link = $"{scheme}://{joinHostPort(host.Trim('[', ']'), WebPort)}/";
            var w = context.Response;
            w.Headers.ContentType = "text/html; charset=utf-8";
            w.Headers.CacheControl = "no-store";
            await http.Write(context, StatusCodes.Status200OK, MovedPage(link));
        }
    }

    /// <summary>path.Base of a URL's path.</summary>
    static string pathBase(string path)
    {
        path = path.TrimEnd('/');
        if (path == "")
        {
            return "/";
        }
        int i = path.LastIndexOf('/');
        return i < 0 ? path : path[(i + 1)..];
    }

    /// <summary>net.SplitHostPort's host; null when it is not host:port.</summary>
    static string? splitHost(string hostport)
    {
        int i = hostport.LastIndexOf(':');
        if (i < 0)
        {
            return null;
        }
        if (hostport.StartsWith('['))
        {
            int end = hostport.IndexOf(']', StringComparison.Ordinal);
            if (end < 0 || end + 1 != i)
            {
                return null;
            }
            return hostport[1..end];
        }
        string host = hostport[..i];
        return host.Contains(':', StringComparison.Ordinal) ? null : host;
    }

    /// <summary>net.JoinHostPort.</summary>
    static string joinHostPort(string host, int port) =>
        (host.Contains(':', StringComparison.Ordinal) ? $"[{host}]" : host) + ":" + strconv.Itoa(port);

    /// <summary>The page that shows the way to gasho-web at link.</summary>
    public static string MovedPage(string link)
    {
        string l = htmlEscape(link);
        return "<!doctype html>\n" +
            "<html lang=\"ja\">\n" +
            "<meta charset=\"utf-8\">\n" +
            "<meta name=\"viewport\" content=\"width=device-width, initial-scale=1\">\n" +
            "<title>Gasho</title>\n" +
            "<body style=\"font-family: system-ui, sans-serif; max-width: 36rem; margin: 3rem auto; padding: 0 1rem; line-height: 1.7\">\n" +
            "<h1 style=\"font-size: 1.3rem\">Gasho の画面は gasho-web に移りました</h1>\n" +
            "<p>ここは Gasho サーバー（gasho-hub）です。画面は gasho-web が配っています。</p>\n" +
            "<p><a href=\"" + l + "\">" + l + "</a></p>\n" +
            "<p style=\"color: #666; font-size: .9rem\">開けないときは、Gasho サーバーのマシンで gasho-web が動いているかを確かめてください。</p>\n" +
            "</body>\n" +
            "</html>\n";
    }

    /// <summary>html.EscapeString: &amp; ' &lt; &gt; " as &amp;amp; &amp;#39; &amp;lt; &amp;gt; &amp;#34;.</summary>
    static string htmlEscape(string s) => s
        .Replace("&", "&amp;", StringComparison.Ordinal)
        .Replace("'", "&#39;", StringComparison.Ordinal)
        .Replace("<", "&lt;", StringComparison.Ordinal)
        .Replace(">", "&gt;", StringComparison.Ordinal)
        .Replace("\"", "&#34;", StringComparison.Ordinal);

    /// <summary>Sends a file with headers, the part a Range asks for if it asks for one.</summary>
    public static Task SendFile(HttpContext context, string file, Dictionary<string, string> headers) => throw new NotImplementedException("4rtofl/Gasho.Hub#211");

    /// <summary>Answers with a line of text.</summary>
    public static Task Text(HttpContext context, int status, string body)
    {
        context.Response.ContentType = "text/plain; charset=utf-8";
        return http.Write(context, status, body);
    }

    /// <summary>The Content-Type of a file's extension, as the TypeScript gasho-hub gives it.</summary>
    public static string Mime(string ext) => ext switch
    {
        "html" => "text/html; charset=utf-8",
        "js" or "mjs" => "text/javascript; charset=utf-8",
        "css" => "text/css; charset=utf-8",
        "json" or "map" => "application/json",
        "svg" => "image/svg+xml",
        "png" => "image/png",
        "ico" => "image/x-icon",
        "webmanifest" => "application/manifest+json",
        "woff2" => "font/woff2",
        "txt" => "text/plain; charset=utf-8",
        "jpg" => "image/jpeg",
        "webp" => "image/webp",
        "mp3" => "audio/mpeg",
        _ => "application/octet-stream",
    };

    /// <summary>The Content-Type of a file.</summary>
    public static string MimeOf(string file) => Mime(strings.TrimPrefix(filepath.Ext(file), "."));

    /// <summary>Decodes %XX as JavaScript's decodeURIComponent does; null where it would throw (a % not followed by two
    /// hex digits, or bytes that are not UTF-8).</summary>
    public static string? DecodeURIComponent(string s) => auth.DecodeURIComponent(s);
}
