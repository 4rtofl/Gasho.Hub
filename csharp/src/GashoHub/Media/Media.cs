// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package media serves the files Claude sends to the person in a session (Claude Code's SendUserFile) to registered
// browsers over HTTP, as media.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and src/media.rs of the
// Rust one do: GET /media/<machine>/<session>?path=<the file's path on the working server>[&download=1]. An image or a
// video is shown in the browser (inline); any other file, and any file with download=1 (as application/octet-stream),
// is saved (attachment), so that no HTML or other page of a session runs on gasho-hub's origin (4rtofl/Gasho.Epic#73).
// The Gasho server asks the working server for the file part by part (the relay's media.get), as the browser reads it,
// and answers Range requests: a video then starts to play at once and can be sought, and Safari plays a video only from
// a server that answers them.
//
// The parts come from a working server, not from a file here, so http.ServeContent (package files) is not used: the
// Range header is read as the TypeScript gasho-hub reads it (byteRange), and several ranges get the whole file.

namespace Gasho.Hub.Media;

using System.Text;
using Gasho.Hub.Auth;
using Gasho.Hub.Db;
using Gasho.Hub.Files;
using Gasho.Hub.HubLog;
using Gasho.Hub.Relay;
using Gasho.Hub.Store;
using Microsoft.AspNetCore.Http;
using Microsoft.Extensions.Primitives;

public static partial class media
{
    /// <summary>Reads length bytes of a file from offset (relay.Hub.Media).</summary>
    public delegate Task<relay.MediaAnswer> Read(string machine, string sessionID, string file, long offset, long length);

    /// <summary>Serves /media/ and hands any other path to Next.</summary>
    public sealed class Media
    {
        /// <summary>Reaches hub.db (the application's), to know the browser of a request's cookie.</summary>
        public db.DB? Ctx { get; set; }

        /// <summary>Reads the parts of the files.</summary>
        public Read? Read { get; set; }

        /// <summary>Serves any other path.</summary>
        public RequestDelegate? Next { get; set; }

        /// <summary>Answers /media/… for a registered browser.</summary>
        public async Task ServeHTTP(HttpContext context)
        {
            string pathname = http.EscapedPath(context.Request);
            if (!pathname.StartsWith("/media/", StringComparison.Ordinal))
            {
                await Next!(context);
                return;
            }
            store.Device? device = null;
            try
            {
                if (auth.ParseDeviceCookie(context.Request.Headers.Cookie.FirstOrDefault() ?? "") is { } cookie)
                {
                    device = store.VerifyDevice(Ctx!, cookie.ID, cookie.Token, store.Browser);
                }
            }
            catch (GoError e)
            {
                hublog.Log($"cannot check the cookie: {fmt.V(e)}");
                await files.Text(context, StatusCodes.Status500InternalServerError, "internal error");
                return;
            }
            if (device is null)
            {
                await files.Text(context, StatusCodes.Status401Unauthorized, "this browser is not registered");
                return;
            }
            await serve(context, pathname);
        }

        static Task fail(HttpContext context, int status, string e)
        {
            context.Response.Headers.CacheControl = "no-store";
            return files.Text(context, status, e);
        }

        /// <summary>Answers GET (and HEAD) /media/&lt;machine&gt;/&lt;session&gt;?path=…[&amp;download=1]: the file, whole
        /// or the range asked for, read from the working server part by part. The working server reads only files that
        /// the session's conversation sent; the type it gives is the only one answered with.</summary>
        internal async Task serve(HttpContext context, string pathname)
        {
            var r = context.Request;
            var h = context.Response.Headers;
            bool head = HttpMethods.IsHead(r.Method);
            if (!HttpMethods.IsGet(r.Method) && !head)
            {
                h.Allow = "GET, HEAD";
                await files.Text(context, StatusCodes.Status405MethodNotAllowed, "method not allowed");
                return;
            }
            string[] segments = pathname["/media/".Length..].Split('/');
            if (segments.Length != 2)
            {
                await fail(context, StatusCodes.Status404NotFound, "not found");
                return;
            }
            // decodeURIComponent throws for a broken escape: not found.
            string? machine = auth.DecodeURIComponent(segments[0]);
            string? sessionID = auth.DecodeURIComponent(segments[1]);
            if (machine is null || sessionID is null)
            {
                await fail(context, StatusCodes.Status404NotFound, "not found");
                return;
            }
            string rawQuery = r.QueryString.HasValue ? r.QueryString.Value![1..] : "";
            string file = queryParam(rawQuery, "path") ?? "";
            bool download = queryParam(rawQuery, "download") is { } d && d != "0";
            if (machine == "" || file == "")
            {
                await fail(context, StatusCodes.Status400BadRequest, "パスの指定が正しくありません。");
                return;
            }

            // What the file is now: the answer, and every part sent, is of that version of it.
            var now = await Read!(machine, sessionID, file, 0, 0);
            if (now.Failed())
            {
                await fail(context, now.Status, now.Error);
                return;
            }
            long size = now.Size, mtime = now.Mtime;
            string mime = now.Mime;
            string etag = "\"" + formatInt36(size) + "-" + formatInt36(mtime) + "\"";
            if (matches(r.Headers.IfNoneMatch, etag))
            {
                h.ETag = etag;
                h.CacheControl = "private, no-cache";
                context.Response.StatusCode = StatusCodes.Status304NotModified;
                return;
            }
            // A Range with If-Range for another version of the file gets the whole file.
            var rng = rangeKind.whole;
            long start = 0, end = 0;
            if (header(r, "If-Range") is not { } ifRange || ifRange == etag)
            {
                if (header(r, "Range") is { } value)
                {
                    (rng, start, end) = byteRange(value, size);
                }
            }
            switch (rng)
            {
                case rangeKind.unsatisfiable:
                    h.ContentRange = "bytes */" + strconv.Itoa(size);
                    await files.Text(context, StatusCodes.Status416RangeNotSatisfiable, "range not satisfiable");
                    return;
                case rangeKind.whole:
                    (start, end) = (0, size - 1);
                    break;
            }
            // Asked to be saved: WebKit takes an image or a video to its URL despite attachment, unless it is untyped
            // (4rtofl/Gasho.Web#59).
            h.ContentType = download ? "application/octet-stream" : mime;
            h.AcceptRanges = "bytes";
            h.ETag = etag;
            h.LastModified = utcString(mtime);
            // The file can change under the same path (Claude sends it again): the browser asks each time, by its ETag.
            h.CacheControl = "private, no-cache";
            h.XContentTypeOptions = "nosniff";
            string disposition = download || !shown(mime) ? "attachment" : "inline";
            h.ContentDisposition = disposition + "; filename*=UTF-8''" + encodeURIComponent(file[(file.LastIndexOf('/') + 1)..]);
            if (mime == "image/svg+xml")
            {
                // Opened on its own, an SVG runs no script and loads nothing.
                h.ContentSecurityPolicy = "default-src 'none'; style-src 'unsafe-inline'; sandbox";
            }
            else if (disposition == "attachment")
            {
                // A file to be saved, should a browser open it all the same, runs nothing either.
                h.ContentSecurityPolicy = "default-src 'none'; sandbox";
            }
            context.Response.ContentLength = end + 1 - start;
            int status = StatusCodes.Status200OK;
            if (rng == rangeKind.part)
            {
                h.ContentRange = "bytes " + strconv.Itoa(start) + "-" + strconv.Itoa(end) + "/" + strconv.Itoa(size);
                status = StatusCodes.Status206PartialContent;
            }
            context.Response.StatusCode = status;
            if (head || end < start)
            {
                return;
            }
            await send(context, machine, sessionID, file, start, end, size, mtime);
        }

        /// <summary>Writes the parts of the file, each asked for while the one before is written. The response is cut
        /// off (the connection is closed) when the file changed or went meanwhile: the browser must not get parts of two
        /// versions.</summary>
        async Task send(HttpContext context, string machine, string sessionID, string file, long start, long end, long size, long mtime)
        {
            var read = Read!;
            Task<relay.MediaAnswer> ask(long offset) => Task.Run(() => read(machine, sessionID, file, offset, Math.Min(relay.MaxMediaPart, end + 1 - offset)));
            var next = ask(start);
            for (long offset = start; offset <= end;)
            {
                long want = Math.Min(relay.MaxMediaPart, end + 1 - offset);
                var got = await next;
                if (got.Failed() || got.Size != size || got.Mtime != mtime || (got.Bytes?.Length ?? 0) != want)
                {
                    context.Abort();
                    return;
                }
                offset += want;
                if (offset <= end)
                {
                    next = ask(offset);
                }
                try
                {
                    await context.Response.Body.WriteAsync(got.Bytes, context.RequestAborted);
                }
                catch (Exception e) when (e is IOException or OperationCanceledException)
                {
                    // The browser is gone; the part asked for ahead is answered to no one.
                    return;
                }
            }
        }
    }

    /// <summary>Whether a file of the type is shown in the browser (an image or a video); any other is saved. The type
    /// is the working server's (lower case), which gives application/octet-stream for a file that is neither.</summary>
    static bool shown(string mime) => mime.StartsWith("image/", StringComparison.Ordinal) || mime.StartsWith("video/", StringComparison.Ordinal);

    /// <summary>A request's header (its values joined by ", "); null when it has none.</summary>
    static string? header(HttpRequest r, string name) =>
        r.Headers.TryGetValue(name, out var v) && v.Count > 0 ? string.Join(", ", (IEnumerable<string?>)v) : null;

    /// <summary>strconv.FormatInt(n, 36).</summary>
    static string formatInt36(long n)
    {
        if (n == 0)
        {
            return "0";
        }
        const string digits = "0123456789abcdefghijklmnopqrstuvwxyz";
        var b = new StringBuilder();
        ulong u = n < 0 ? (ulong)-(n + 1) + 1 : (ulong)n;
        while (u > 0)
        {
            b.Insert(0, digits[(int)(u % 36)]);
            u /= 36;
        }
        return n < 0 ? "-" + b : b.ToString();
    }

    internal enum rangeKind
    {
        whole,
        part,
        unsatisfiable,
    }

    /// <summary>Number.MAX_SAFE_INTEGER.</summary>
    const long maxSafe = 9_007_199_254_740_991;

    /// <summary>The bytes a Range header asks for, of a file of size bytes ([start, end], end included): unsatisfiable
    /// when the file has none of them, whole when the whole file is to be sent (a Range that is not understood, or
    /// several ranges, which a server may answer with the whole file). /^\s*bytes\s*=\s*(\d*)\s*-\s*(\d*)\s*$/i.
    /// </summary>
    internal static (rangeKind Kind, long Start, long End) byteRange(string value, long size)
    {
        string h = trimJS(value);
        // The first five bytes, "bytes" in any case: a letter that is not ASCII is not one of them.
        if (h.Length < 5 || !h[..5].All(char.IsAscii) || !h[..5].Equals("bytes", StringComparison.OrdinalIgnoreCase))
        {
            return (rangeKind.whole, 0, 0);
        }
        string afterBytes = trimStartJS(h[5..]);
        if (!afterBytes.StartsWith('='))
        {
            return (rangeKind.whole, 0, 0);
        }
        var (from, to, ok) = strings.Cut(afterBytes[1..], "-");
        if (!ok)
        {
            return (rangeKind.whole, 0, 0);
        }
        (from, to) = (trimJS(from), trimJS(to));
        if (!from.All(char.IsAsciiDigit) || !to.All(char.IsAsciiDigit))
        {
            return (rangeKind.whole, 0, 0);
        }
        // JavaScript's Number() of a long string of digits: past what an int64 holds is past the safe integers too.
        static long number(string s) => strconv.ParseInt(s, 64) ?? long.MaxValue;
        if (from == "" && to == "")
        {
            return (rangeKind.whole, 0, 0);
        }
        if (from == "")
        {
            // The last `to` bytes.
            long n = number(to);
            if (n == 0 || size == 0)
            {
                return (rangeKind.unsatisfiable, 0, 0);
            }
            return (rangeKind.part, Math.Max(size - Math.Min(n, size), 0), size - 1);
        }
        long start = number(from);
        long last = to != "" ? number(to) : maxSafe;
        if (start > maxSafe || last > maxSafe || last < start)
        {
            return (rangeKind.whole, 0, 0);
        }
        if (start >= size)
        {
            return (rangeKind.unsatisfiable, 0, 0);
        }
        return (rangeKind.part, start, Math.Min(last, size - 1));
    }

    /// <summary>\s of a JavaScript regular expression.</summary>
    static bool isJSSpace(char r) => r is '\t' or '\n' or '\v' or '\f' or '\r' or ' ' or '\u00a0' or '\u1680' or '\u2028' or '\u2029'
        or '\u202f' or '\u205f' or '\u3000' or '\ufeff' or (>= '\u2000' and <= '\u200a');

    static string trimStartJS(string s)
    {
        int i = 0;
        while (i < s.Length && isJSSpace(s[i]))
        {
            i++;
        }
        return s[i..];
    }

    static string trimJS(string s)
    {
        s = trimStartJS(s);
        int j = s.Length;
        while (j > 0 && isJSSpace(s[j - 1]))
        {
            j--;
        }
        return s[..j];
    }

    /// <summary>Whether If-None-Match headers name etag (or any).</summary>
    internal static bool matches(StringValues values, string etag)
    {
        foreach (string? v in values)
        {
            foreach (string t in (v ?? "").Split(','))
            {
                string tag = strings.TrimSpace(t);
                if (tag == "*" || tag == etag || tag == "W/" + etag)
                {
                    return true;
                }
            }
        }
        return false;
    }

    /// <summary>The most milliseconds a JavaScript Date holds.</summary>
    const long maxDate = 8_640_000_000_000_000;

    static readonly string[] days = ["Sun", "Mon", "Tue", "Wed", "Thu", "Fri", "Sat"];
    static readonly string[] months = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

    /// <summary>JavaScript's toUTCString of a time in milliseconds, as Go's time formats it ("Mon, 02 Jan 2006 15:04:05
    /// GMT"), for any year a Date holds.</summary>
    internal static string utcString(long ms)
    {
        if (ms > maxDate || ms < -maxDate)
        {
            return "Invalid Date";
        }
        long secs = Math.DivRem(ms, 1000, out long rem) - (rem < 0 ? 1 : 0);
        long day = Math.DivRem(secs, 86400, out long s) - (s < 0 ? 1 : 0);
        if (s < 0)
        {
            s += 86400;
        }
        // The civil date of a day from 1970-01-01, in the proleptic Gregorian calendar.
        long z = day + 719468;
        long era = (z >= 0 ? z : z - 146096) / 146097;
        long doe = z - era * 146097;
        long yoe = (doe - doe / 1460 + doe / 36524 - doe / 146096) / 365;
        long doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
        long mp = (5 * doy + 2) / 153;
        long d = doy - (153 * mp + 2) / 5 + 1;
        long m = mp < 10 ? mp + 3 : mp - 9;
        long y = yoe + era * 400 + (m <= 2 ? 1 : 0);
        int weekday = (int)(((day + 4) % 7 + 7) % 7);
        string year = y < 0 ? "-" + (-y).ToString("D4", System.Globalization.CultureInfo.InvariantCulture) : y.ToString("D4", System.Globalization.CultureInfo.InvariantCulture);
        return $"{days[weekday]}, {d:D2} {months[m - 1]} {year} {s / 3600:D2}:{s / 60 % 60:D2}:{s % 60:D2} GMT";
    }

    /// <summary>The first value of name in a query, as URLSearchParams.get reads it; null when the query has none.
    /// </summary>
    internal static string? queryParam(string query, string name)
    {
        foreach (string pair in query.Split('&'))
        {
            var (k, v, _) = strings.Cut(pair, "=");
            if (decodeForm(k) == name)
            {
                return decodeForm(v);
            }
        }
        return null;
    }

    /// <summary>Decodes a part of a query as URLSearchParams does: + is a space, %XX a byte (a % without two hex digits
    /// stays as it is), and each run of bytes that are not UTF-8 becomes U+FFFD.</summary>
    static string decodeForm(string s)
    {
        byte[] input = utf8.Encode(s.Replace('+', ' '));
        var b = new List<byte>(input.Length);
        for (int i = 0; i < input.Length; i++)
        {
            if (input[i] == '%' && i + 2 < input.Length && char.IsAsciiHexDigit((char)input[i + 1]) && char.IsAsciiHexDigit((char)input[i + 2]))
            {
                b.Add(Convert.ToByte(Encoding.ASCII.GetString(input, i + 1, 2), 16));
                i += 2;
                continue;
            }
            b.Add(input[i]);
        }
        return toValidUTF8([.. b]);
    }

    /// <summary>strings.ToValidUTF8(s, "\ufffd"): each run of bytes that start no rune is one U+FFFD.</summary>
    static string toValidUTF8(byte[] s)
    {
        if (System.Text.Unicode.Utf8.IsValid(s))
        {
            return Encoding.UTF8.GetString(s);
        }
        var output = new StringBuilder(s.Length);
        bool invalid = false;
        for (int i = 0; i < s.Length;)
        {
            int r = utf8.DecodeRune(s.AsSpan(i), out int size);
            if (r < 0)
            {
                if (!invalid)
                {
                    output.Append('\ufffd');
                    invalid = true;
                }
                i++;
                continue;
            }
            invalid = false;
            output.Append(char.ConvertFromUtf32(r));
            i += size;
        }
        return output.ToString();
    }

    /// <summary>JavaScript's encodeURIComponent: all but A-Z a-z 0-9 - _ . ! ~ * ' ( ) is escaped, as the bytes of its
    /// UTF-8.</summary>
    internal static string encodeURIComponent(string s)
    {
        const string hex = "0123456789ABCDEF";
        var b = new StringBuilder();
        foreach (byte c in utf8.Encode(s))
        {
            if (c < 0x80 && (char.IsAsciiLetterOrDigit((char)c) || "-_.!~*'()".Contains((char)c, StringComparison.Ordinal)))
            {
                b.Append((char)c);
                continue;
            }
            b.Append('%').Append(hex[c >> 4]).Append(hex[c & 15]);
        }
        return b.ToString();
    }
}
