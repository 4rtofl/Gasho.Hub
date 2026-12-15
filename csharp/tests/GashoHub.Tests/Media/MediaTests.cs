// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/media/media_test.go.

namespace Gasho.Hub.Tests.Media;

using System.Text;
using Gasho.Hub.Media;
using Gasho.Hub.Relay;

public sealed class MediaTests
{
    [Theory]
    // apps/hub/test/media.test.ts:194 (4rtofl/Gasho 3cbef57): one range, several or one it does not understand mean the
    // whole file.
    [InlineData("bytes=0-499", 1000, "part", 0, 499)]
    [InlineData("bytes=500-", 1000, "part", 500, 999)]
    [InlineData("bytes=900-2000", 1000, "part", 900, 999)]
    [InlineData("bytes=-100", 1000, "part", 900, 999)]
    [InlineData("bytes=-2000", 1000, "part", 0, 999)]
    [InlineData("bytes=1000-", 1000, "unsatisfiable", 0, 0)]
    [InlineData("bytes=-0", 1000, "unsatisfiable", 0, 0)]
    [InlineData("bytes=0-", 0, "unsatisfiable", 0, 0)]
    [InlineData("bytes=0-1,5-6", 1000, "whole", 0, 0)]
    [InlineData("bytes=5-1", 1000, "whole", 0, 0)]
    [InlineData("items=0-1", 1000, "whole", 0, 0)]
    [InlineData("bytes=-", 1000, "whole", 0, 0)]
    // src/media.rs of the Rust gasho-hub.
    [InlineData(" Bytes = 2 - 4 ", 10, "part", 2, 4)]
    [InlineData("bytes=99999999999999999999-", 10, "whole", 0, 0)]
    public void TestByteRange(string header, long size, string kind, long start, long end)
    {
        var want = kind switch { "part" => media.rangeKind.part, "unsatisfiable" => media.rangeKind.unsatisfiable, _ => media.rangeKind.whole };
        Assert.Equal((want, start, end), media.byteRange(header, size));
    }

    [Fact]
    public void TestJavaScriptForms()
    {
        Assert.Equal("Thu, 01 Jan 1970 00:00:00 GMT", media.utcString(0));
        Assert.Equal("Invalid Date", media.utcString(9_000_000_000_000_000));
        Assert.True(media.matches("W/\"a\", \"b\"", "\"a\"") && !media.matches("\"b\"", "\"a\"") && media.matches("*", "\"a\""), "matches");
        foreach (var (q, want) in new Dictionary<string, string>
        {
            ["x=1&path=%2Fa%20b+c.png"] = "/a b c.png",
            ["path=%2Fa%zz"] = "/a%zz",
            ["path=%FF"] = "\uFFFD",
            ["x=1"] = "",
        })
        {
            Assert.True((media.queryParam(q, "path") ?? "") == want, $"queryParam({q}, path) = {media.queryParam(q, "path")}, want {want}");
        }
        Assert.Equal("a%20b(1)!.svg", media.encodeURIComponent("a b(1)!.svg"));
        Assert.Equal("%E7%94%BB.png", media.encodeURIComponent("画.png"));
    }

    /// <summary>A file on a working server, read as media.get reads it.</summary>
    static media.Read fakeFile(string mime, byte[] data) => (_, _, _, offset, length) =>
    {
        long size = data.Length;
        return Task.FromResult(new relay.MediaAnswer
        {
            Mime = mime,
            Size = size,
            Mtime = 1_700_000_000_000,
            Offset = offset,
            Bytes = data[(int)Math.Min(offset, size)..(int)Math.Min(offset + length, size)],
        });
    };

    /// <summary>url.QueryEscape.</summary>
    static string queryEscape(string s)
    {
        var b = new StringBuilder();
        foreach (byte c in Encoding.UTF8.GetBytes(s))
        {
            if (char.IsAsciiLetterOrDigit((char)c) || c is (byte)'-' or (byte)'_' or (byte)'.' or (byte)'~')
            {
                b.Append((char)c);
            }
            else if (c == ' ')
            {
                b.Append('+');
            }
            else
            {
                b.Append('%').Append(c.ToString("X2", System.Globalization.CultureInfo.InvariantCulture));
            }
        }
        return b.ToString();
    }

    /// <summary>Asks /media/m/s for file (and download), with the request's headers.</summary>
    static async Task<httptest.Recorded> get(media.Read read, string file, string download, params string[] headers)
    {
        // url.Values.Encode: its keys in order.
        string q = (download != "" ? "download=" + queryEscape(download) + "&" : "") + "path=" + queryEscape(file);
        var c = httptest.NewRequest("GET", "/media/m/s?" + q);
        for (int i = 0; i + 1 < headers.Length; i += 2)
        {
            c.Request.Headers[headers[i]] = headers[i + 1];
        }
        await new media.Media { Read = read }.serve(c, Gasho.Hub.Go.http.EscapedPath(c.Request));
        return new httptest.Recorded(c);
    }

    // An image or a video is shown in the browser; with download=1 it is saved. Any other file (the working server gives
    // application/octet-stream for it, or a type of its own) is always saved, its name in filename*, and its bytes are
    // the file's, across parts of media.get (4rtofl/Gasho.Epic#73).
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#215")]
    public async Task TestDispositionIsInlineOnlyForImagesAndVideosNotToBeDownloaded()
    {
        byte[] big = [.. Enumerable.Repeat("0123456789abcdef"u8.ToArray(), (int)(relay.MaxMediaPart / 16 * 2 + 3)).SelectMany(b => b)];
        foreach (var (file, mime, download, data, want) in new (string, string, string, byte[], string)[]
        {
            ("/tmp/a.png", "image/png", "", "png"u8.ToArray(), "inline; filename*=UTF-8''a.png"),
            ("/tmp/v.mp4", "video/mp4", "", "mp4"u8.ToArray(), "inline; filename*=UTF-8''v.mp4"),
            ("/tmp/a.png", "image/png", "1", "png"u8.ToArray(), "attachment; filename*=UTF-8''a.png"),
            ("/tmp/v.mp4", "video/mp4", "1", "mp4"u8.ToArray(), "attachment; filename*=UTF-8''v.mp4"),
            ("/tmp/写真 1.png", "image/png", "1", "png"u8.ToArray(), "attachment; filename*=UTF-8''%E5%86%99%E7%9C%9F%201.png"),
            ("/tmp/a.png", "image/png", "0", "png"u8.ToArray(), "inline; filename*=UTF-8''a.png"),
            ("/tmp/資料 一覧.zip", "application/octet-stream", "", big, "attachment; filename*=UTF-8''%E8%B3%87%E6%96%99%20%E4%B8%80%E8%A6%A7.zip"),
            ("/tmp/report.pdf", "application/octet-stream", "", "%PDF-1.7"u8.ToArray(), "attachment; filename*=UTF-8''report.pdf"),
            ("/tmp/a b.csv", "application/octet-stream", "", "a,b\n1,2\n"u8.ToArray(), "attachment; filename*=UTF-8''a%20b.csv"),
            // A working server that still gives a type of its own: HTML is saved, not run.
            ("/tmp/x.html", "text/html", "", "<script>alert(1)</script>"u8.ToArray(), "attachment; filename*=UTF-8''x.html"),
            ("/tmp/x.html", "application/octet-stream", "1", "<p>"u8.ToArray(), "attachment; filename*=UTF-8''x.html"),
        })
        {
            var w = await get(fakeFile(mime, data), file, download);
            var h = w.Header;
            // Asked to be saved, any file is untyped: WebKit saves an image or a video only then (4rtofl/Gasho.Web#59).
            string wantMime = download != "" && download != "0" ? "application/octet-stream" : mime;
            Assert.True(w.Code == 200 && h.ContentDisposition == want && h.ContentType == wantMime &&
                h.XContentTypeOptions == "nosniff" && w.Body.AsSpan().SequenceEqual(data), $"{file} (download={download}): {w.Code} {h.ContentDisposition}, {w.Body.Length} bytes");
            string csp = h.ContentSecurityPolicy.ToString();
            Assert.True(want.StartsWith("attachment", StringComparison.Ordinal) == (csp == "default-src 'none'; sandbox"), $"{file} (download={download}): Content-Security-Policy {csp}");
        }
        // An SVG keeps its own policy, shown or saved.
        foreach (string download in new[] { "", "1" })
        {
            var h = (await get(fakeFile("image/svg+xml", "<svg/>"u8.ToArray()), "/tmp/a.svg", download)).Header;
            Assert.True(h.ContentSecurityPolicy == "default-src 'none'; style-src 'unsafe-inline'; sandbox", $"svg (download={download}): {h.ContentSecurityPolicy}");
        }
    }

    // A file to be saved is read by Range, If-Range and ETag as an image or a video is.
    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#215")]
    public async Task TestADownloadAnswersRangesAsBefore()
    {
        var read = fakeFile("application/octet-stream", "0123456789"u8.ToArray());
        var w = await get(read, "/tmp/a.zip", "", "Range", "bytes=2-4");
        string etag = w.Header.ETag.ToString();
        Assert.True(w.Code == 206 && w.Text == "234" && w.Header.ContentRange == "bytes 2-4/10" &&
            w.Header.ContentDisposition.ToString().StartsWith("attachment;", StringComparison.Ordinal) && etag != "", $"range: {w}");
        w = await get(read, "/tmp/a.zip", "1", "Range", "bytes=8-", "If-Range", etag);
        Assert.True(w.Code == 206 && w.Text == "89", $"if-range: {w}");
        w = await get(read, "/tmp/a.zip", "1", "Range", "bytes=8-", "If-Range", "\"other\"");
        Assert.True(w.Code == 200 && w.Text == "0123456789", $"if-range of another version: {w}");
        w = await get(read, "/tmp/a.zip", "", "If-None-Match", etag);
        Assert.True(w.Code == 304 && w.Body.Length == 0, $"if-none-match: {w.Code}");
        w = await get(read, "/tmp/a.zip", "", "Range", "bytes=10-");
        Assert.Equal(416, w.Code);
    }
}
