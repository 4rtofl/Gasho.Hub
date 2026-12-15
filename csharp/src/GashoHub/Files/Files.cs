// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package files serves what gasho-hub serves beside /api/ and the WebSocket relay, as go/internal/files: the installed
// plugins' files (/plugins/), to registered browsers only, with the part a Range asks for. It served the screen too,
// until gasho-web took it over (4rtofl/Gasho.Epic#4): a browser that opens gasho-hub now is shown where gasho-web is.
//
// A plugin's file is sent as http.ServeContent of Go sends one, with no time of change: the part (or the parts) a Range
// asks for, 304 for If-None-Match: *, 412 for an If-Match other than *.

namespace Gasho.Hub.Files;

using System.Security.Cryptography;
using Gasho.Hub.Auth;
using Gasho.Hub.HubLog;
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
        async Task servePlugin(HttpContext context, string pathname)
        {
            bool registered = false;
            if (Registered is not null)
            {
                try
                {
                    registered = Registered(context.Request);
                }
                catch (GoError e)
                {
                    hublog.Log($"cannot check the cookie: {e.Message}");
                    await Text(context, StatusCodes.Status500InternalServerError, "internal error");
                    return;
                }
            }
            if (!registered)
            {
                await Text(context, StatusCodes.Status401Unauthorized, "this browser is not registered");
                return;
            }
            var parts = new List<string>();
            foreach (string p in strings.TrimPrefix(pathname, "/plugins/").Split('/'))
            {
                if (DecodeURIComponent(p) is not { } decoded)
                {
                    await Text(context, StatusCodes.Status404NotFound, "not found");
                    return;
                }
                parts.Add(decoded);
            }
            string id = parts[0], hash = parts.Count > 1 ? parts[1] : "", rest = parts.Count > 2 ? string.Join('/', parts[2..]) : "";
            if (PluginFile?.Invoke(id, hash, rest) is not { } file)
            {
                await Text(context, StatusCodes.Status404NotFound, "not found");
                return;
            }
            await SendFile(context, file, new()
            {
                ["Content-Type"] = MimeOf(file),
                ["Cache-Control"] = "private, max-age=31536000, immutable",
                ["X-Content-Type-Options"] = "nosniff",
            });
        }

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

    /// <summary>Sends a file with headers, the part a Range asks for if it asks for one. One that cannot be opened
    /// (removed since it was found, as by an update) is answered with 500.</summary>
    public static async Task SendFile(HttpContext context, string file, Dictionary<string, string> headers)
    {
        FileStream opened;
        try
        {
            opened = new FileStream(file, FileMode.Open, FileAccess.Read, FileShare.ReadWrite | FileShare.Delete, 1, FileOptions.Asynchronous);
        }
        catch (Exception e) when (e is IOException or UnauthorizedAccessException)
        {
            hublog.Log($"cannot read {file}: open {file}: {syscall.ErrorText(e)}");
            await Text(context, StatusCodes.Status500InternalServerError, "internal error");
            return;
        }
        await using (opened)
        {
            var w = context.Response;
            foreach (var (k, v) in headers)
            {
                w.Headers[k] = v;
            }
            await serveContent(context, opened);
        }
    }

    /// <summary>A part of a file a Range asks for.</summary>
    readonly record struct httpRange(long Start, long Length)
    {
        public string ContentRange(long size) => $"bytes {Start}-{Start + Length - 1}/{size}";
    }

    const string errNoOverlap = "invalid range: failed to overlap";

    /// <summary>textproto.TrimString: s without the spaces and tabs (and line ends) at its ends.</summary>
    static string trimString(string s) => s.Trim(' ', '\t', '\n', '\r');

    /// <summary>The parts of a file of size the Range header s asks for (http.parseRange); error says what is wrong
    /// with it.</summary>
    static List<httpRange>? parseRange(string s, long size, out string? error)
    {
        error = null;
        if (s == "")
        {
            return null;
        }
        const string b = "bytes=";
        if (!s.StartsWith(b, StringComparison.Ordinal))
        {
            error = "invalid range";
            return null;
        }
        var ranges = new List<httpRange>();
        bool noOverlap = false;
        foreach (string part in s[b.Length..].Split(','))
        {
            string ra = trimString(part);
            if (ra == "")
            {
                continue;
            }
            var (start, end, ok) = strings.Cut(ra, "-");
            if (!ok)
            {
                error = "invalid range";
                return null;
            }
            (start, end) = (trimString(start), trimString(end));
            httpRange r;
            if (start == "")
            {
                // A suffix: the last bytes of the file.
                if (end == "" || end[0] == '-' || strconv.ParseInt(end) is not { } n || n < 0)
                {
                    error = "invalid range";
                    return null;
                }
                n = Math.Min(n, size);
                r = new httpRange(size - n, n);
            }
            else
            {
                if (strconv.ParseInt(start) is not { } i || i < 0)
                {
                    error = "invalid range";
                    return null;
                }
                if (i >= size)
                {
                    // It begins after the content: it does not overlap.
                    noOverlap = true;
                    continue;
                }
                if (end == "")
                {
                    r = new httpRange(i, size - i);
                }
                else
                {
                    if (strconv.ParseInt(end) is not { } j || i > j)
                    {
                        error = "invalid range";
                        return null;
                    }
                    j = Math.Min(j, size - 1);
                    r = new httpRange(i, j - i + 1);
                }
            }
            ranges.Add(r);
        }
        if (noOverlap && ranges.Count == 0)
        {
            error = errNoOverlap;
            return null;
        }
        return ranges;
    }

    /// <summary>serveError of net/http: the headers meant for the content taken away, then http.Error.</summary>
    static Task serveError(HttpContext context, string text, int code)
    {
        var h = context.Response.Headers;
        foreach (string k in (string[])["Cache-Control", "Content-Encoding", "ETag", "Last-Modified"])
        {
            h.Remove(k);
        }
        return http.Error(context, text, code);
    }

    /// <summary>Whether an If-Match or If-None-Match of a request (h) names "*" before any other tag: Go's checks of
    /// them with no ETag of the content (one that names another tag matches nothing).</summary>
    static bool? matchesAny(string h)
    {
        if (h == "")
        {
            return null;
        }
        string buf = h;
        while (true)
        {
            buf = trimString(buf);
            if (buf.Length == 0)
            {
                return false;
            }
            if (buf[0] == ',')
            {
                buf = buf[1..];
                continue;
            }
            if (buf[0] == '*')
            {
                return true;
            }
            // An entity tag: W/"..." or "...". The content has no ETag, so it never matches.
            if (scanETag(buf) is not { } remain)
            {
                return false;
            }
            buf = remain;
        }
    }

    /// <summary>http.scanETag: what follows the entity tag at the start of s; null when s does not start with one.
    /// </summary>
    static string? scanETag(string s)
    {
        s = trimString(s);
        int start = 0;
        if (s.StartsWith("W/", StringComparison.Ordinal))
        {
            start = 2;
        }
        if (s.Length - start < 2 || s[start] != '"')
        {
            return null;
        }
        for (int i = start + 1; i < s.Length; i++)
        {
            char c = s[i];
            if (c == 0x21 || (c >= 0x23 && c <= 0x7E) || c >= 0x80)
            {
                continue;
            }
            if (c == '"')
            {
                return s[(i + 1)..];
            }
            return null;
        }
        return null;
    }

    /// <summary>http.ServeContent with no name and no time of change (the content's type is in the headers already),
    /// with no Accept-Ranges unless a Range is asked for: what the TypeScript gasho-hub answers to a request without
    /// one stays as it was.</summary>
    static async Task serveContent(HttpContext context, FileStream content)
    {
        var r = context.Request;
        var w = context.Response;
        bool getOrHead = HttpMethods.IsGet(r.Method) || HttpMethods.IsHead(r.Method);
        // The preconditions (RFC 7232 section 6), of a content with no ETag and no time of change.
        if (matchesAny(r.Headers.IfMatch.ToString()) == false)
        {
            w.StatusCode = StatusCodes.Status412PreconditionFailed;
            return;
        }
        if (matchesAny(r.Headers.IfNoneMatch.ToString()) == true)
        {
            if (getOrHead)
            {
                w.Headers.Remove("Content-Type");
                w.Headers.Remove("Content-Length");
                w.Headers.Remove("Content-Encoding");
                w.StatusCode = StatusCodes.Status304NotModified;
            }
            else
            {
                w.StatusCode = StatusCodes.Status412PreconditionFailed;
            }
            return;
        }
        string asked = r.Headers.Range.ToString();
        string rangeReq = asked;
        // An If-Range names an ETag or a time, neither of which this content has: the whole of it is sent.
        if (rangeReq != "" && getOrHead && r.Headers.IfRange.ToString() != "")
        {
            rangeReq = "";
        }
        string ctype = w.Headers.ContentType.ToString();
        long size = content.Length;
        long sendSize = size;
        int code = StatusCodes.Status200OK;
        var ranges = parseRange(rangeReq, size, out string? error);
        if (error == errNoOverlap && size == 0)
        {
            // A Range of a file of nothing: the file (nothing), not 416.
            (ranges, error) = (null, null);
        }
        if (error is not null)
        {
            if (error == errNoOverlap)
            {
                w.Headers.ContentRange = $"bytes */{size}";
            }
            await serveError(context, error, StatusCodes.Status416RangeNotSatisfiable);
            return;
        }
        if (ranges is not null && ranges.Sum(x => x.Length) > size)
        {
            // More than the file itself: the Range is not heeded.
            ranges = null;
        }
        string? boundary = null;
        if (ranges is { Count: 1 })
        {
            sendSize = ranges[0].Length;
            code = StatusCodes.Status206PartialContent;
            w.Headers.ContentRange = ranges[0].ContentRange(size);
        }
        else if (ranges is { Count: > 1 })
        {
            boundary = Convert.ToHexStringLower(RandomNumberGenerator.GetBytes(30));
            sendSize = 0;
            for (int i = 0; i < ranges.Count; i++)
            {
                sendSize += partHeader(boundary, i, ranges[i], ctype, size).Length + ranges[i].Length;
            }
            sendSize += closing(boundary).Length;
            code = StatusCodes.Status206PartialContent;
            w.Headers.ContentType = "multipart/byteranges; boundary=" + boundary;
        }
        if (asked != "")
        {
            w.Headers.AcceptRanges = "bytes";
        }
        if (string.IsNullOrEmpty(w.Headers.ContentEncoding))
        {
            w.ContentLength = sendSize;
        }
        w.StatusCode = code;
        if (HttpMethods.IsHead(r.Method))
        {
            return;
        }
        if (ranges is not { Count: > 0 })
        {
            await copyN(content, 0, size, w.Body, context.RequestAborted);
        }
        else if (boundary is null)
        {
            await copyN(content, ranges[0].Start, ranges[0].Length, w.Body, context.RequestAborted);
        }
        else
        {
            for (int i = 0; i < ranges.Count; i++)
            {
                await w.Body.WriteAsync(partHeader(boundary, i, ranges[i], ctype, size), context.RequestAborted);
                await copyN(content, ranges[i].Start, ranges[i].Length, w.Body, context.RequestAborted);
            }
            await w.Body.WriteAsync(closing(boundary), context.RequestAborted);
        }
    }

    /// <summary>What multipart.Writer writes before a part of the content: its boundary and its headers, sorted.
    /// </summary>
    static byte[] partHeader(string boundary, int i, httpRange ra, string ctype, long size) =>
        utf8.Encode((i == 0 ? "" : "\r\n") + "--" + boundary + "\r\n" +
            "Content-Range: " + ra.ContentRange(size) + "\r\n" +
            "Content-Type: " + ctype + "\r\n\r\n");

    /// <summary>What multipart.Writer's Close writes.</summary>
    static byte[] closing(string boundary) => utf8.Encode("\r\n--" + boundary + "--\r\n");

    /// <summary>io.CopyN from start of content: length bytes, fewer if the file is shorter now.</summary>
    static async Task copyN(FileStream content, long start, long length, Stream to, CancellationToken ct)
    {
        content.Seek(start, SeekOrigin.Begin);
        byte[] buf = new byte[Math.Min(length, 32 * 1024)];
        while (length > 0)
        {
            int n = await content.ReadAsync(buf.AsMemory(0, (int)Math.Min(buf.Length, length)), ct);
            if (n == 0)
            {
                return;
            }
            await to.WriteAsync(buf.AsMemory(0, n), ct);
            length -= n;
        }
    }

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
