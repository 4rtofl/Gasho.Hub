// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/files/files_test.go, moved_test.go and plugins_test.go.

namespace Gasho.Hub.Tests.Files;

using Gasho.Hub.Files;
using Microsoft.AspNetCore.Http;
using Microsoft.AspNetCore.Http.Features;
using static Gasho.Hub.Files.files;

public sealed class FilesTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    [Fact]
    public void TestPathsAreDecodedAsDecodeURIComponentDecodesThem()
    {
        foreach (var (@in, want) in new Dictionary<string, string> { ["/a%20b"] = "/a b", ["/%E3%81%82"] = "/あ", ["/plain"] = "/plain", ["/%2e%2e/x"] = "/../x", ["/%41"] = "/A" })
        {
            Assert.True(DecodeURIComponent(@in) == want, $"{@in}: \"{DecodeURIComponent(@in)}\", want \"{want}\"");
        }
        foreach (string @in in (string[])["/%", "/%4", "/%zz", "/%E0%A4", "/%FF"])
        {
            Assert.True(DecodeURIComponent(@in) is null, $"{@in}: \"{DecodeURIComponent(@in)}\", want an error");
        }
    }

    [Fact]
    public void TestTypesOfTheFiles()
    {
        foreach (var (file, want) in new Dictionary<string, string>
        {
            ["index.html"] = "text/html; charset=utf-8", ["a.mjs"] = "text/javascript; charset=utf-8", ["x.map"] = "application/json",
            ["m.webmanifest"] = "application/manifest+json", ["f.woff2"] = "font/woff2", ["noext"] = "application/octet-stream",
            ["a.HTML"] = "application/octet-stream",
        })
        {
            Assert.True(MimeOf(file) == want, $"{file}: \"{MimeOf(file)}\", want \"{want}\"");
        }
    }

    [Fact]
    public void TestThePageThatShowsTheWayToGashoWebEscapesItsLink()
    {
        string page = MovedPage("http://x\"><script>:7740/");
        Assert.True(!page.Contains("<script>", StringComparison.Ordinal) && page.Contains("href=\"http://x&#34;&gt;&lt;script&gt;:7740/\"", StringComparison.Ordinal), page);
    }

    /// <summary>What a request (httptest.NewRequest) to f is answered with (httptest.NewRecorder).</summary>
    static async Task<(int Code, IHeaderDictionary Header, string Body)> ask(Files f, string method, string path, params (string, string)[] headers)
    {
        var context = new DefaultHttpContext();
        var r = context.Request;
        r.Method = method;
        r.Path = path;
        context.Features.Get<IHttpRequestFeature>()!.RawTarget = path;
        foreach (var (k, v) in headers)
        {
            r.Headers[k] = v;
        }
        var body = new MemoryStream();
        context.Response.Body = body;
        await f.ServeHTTP(context);
        return (context.Response.StatusCode, context.Response.Headers, utf8.Decode(body.ToArray()));
    }

    // plugins.test.ts:119 (4rtofl/Gasho 3cbef57): a plugin's files, to registered browsers only, and nothing outside the
    // plugin's version.
    [Fact]
    public async Task TestAPluginsFilesGoToRegisteredBrowsersOnly()
    {
        string file = Path.Combine(t.TempDir(), "web.js");
        System.IO.File.WriteAllText(file, "export default {}");
        var asked = new List<string>();
        GoError? failure = null;
        var f = new Files
        {
            Registered = r => failure is null ? r.Headers.Cookie.ToString() == "ok" : throw failure,
            PluginFile = (id, hash, rel) =>
            {
                asked.Add(id + "|" + hash + "|" + rel);
                return id == "hello" && hash == "0123456789abcdef" && rel == "web.js" ? file : null;
            },
        };
        Task<(int Code, IHeaderDictionary Header, string Body)> get(string path, string cookie) =>
            cookie == "" ? ask(f, "GET", path) : ask(f, "GET", path, ("Cookie", cookie));
        var w = await get("/plugins/hello/0123456789abcdef/web.js", "ok");
        Assert.True(w.Code == 200 && w.Body == "export default {}" && w.Header.CacheControl == "private, max-age=31536000, immutable" &&
            w.Header.XContentTypeOptions == "nosniff" && w.Header.ContentType == "text/javascript; charset=utf-8", $"{w.Code} {string.Join("; ", w.Header)} {w.Body}");
        foreach (string path in (string[])["/plugins/hello/0123456789abcdef/..%2Fhello%2Fweb.js", "/plugins/hello/0123456789abcdef/%E0%A4", "/plugins/hello"])
        {
            w = await get(path, "ok");
            Assert.True(w.Code == 404 && w.Body == "not found", $"{path}: {w.Code} {w.Body}");
        }
        w = await get("/plugins/hello/0123456789abcdef/web.js", "");
        Assert.True(w.Code == 401 && w.Body == "this browser is not registered", $"no cookie: {w.Code} {w.Body}");
        failure = new GoError("db");
        w = await get("/plugins/hello/0123456789abcdef/web.js", "ok");
        Assert.True(w.Code == 500 && w.Body == "internal error", $"a failure: {w.Code} {w.Body}");
        Assert.Equal(["hello|0123456789abcdef|web.js", "hello|0123456789abcdef|../hello/web.js", "hello||"], asked);
    }

    // A plugin's file is sent in parts for a Range (its media, say), as the screen's files were.
    [Fact]
    public async Task TestAPluginsFileIsSentInPartsForARange()
    {
        string file = Path.Combine(t.TempDir(), "clip.mp3");
        System.IO.File.WriteAllText(file, "0123456789");
        var f = new Files
        {
            Registered = _ => true,
            PluginFile = (_, _, _) => file,
        };
        Task<(int Code, IHeaderDictionary Header, string Body)> get(string method, string rng) =>
            rng == "" ? ask(f, method, "/plugins/p/0123456789abcdef/clip.mp3") : ask(f, method, "/plugins/p/0123456789abcdef/clip.mp3", ("Range", rng));
        var w = await get("GET", "bytes=2-5");
        Assert.True(w.Code == 206 && w.Body == "2345" && w.Header.ContentRange == "bytes 2-5/10" && w.Header.AcceptRanges == "bytes" && w.Header.ContentType == "audio/mpeg",
            $"{w.Code} {string.Join("; ", w.Header)} {w.Body}");
        w = await get("GET", "bytes=-3");
        Assert.True(w.Code == 206 && w.Body == "789", $"the last bytes: {w.Code} {w.Body}");
        w = await get("GET", "bytes=20-");
        Assert.True(w.Code == 416 && w.Header.ContentRange == "bytes */10", $"out of the file: {w.Code} {string.Join("; ", w.Header)}");
        w = await get("HEAD", "");
        Assert.True(w.Code == 200 && w.Header.ContentLength == 10 && w.Body.Length == 0, $"HEAD: {w.Code} {string.Join("; ", w.Header)}");
    }
}
