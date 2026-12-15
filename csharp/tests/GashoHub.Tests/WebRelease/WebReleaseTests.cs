// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/webrelease/webrelease_test.go: gasho-web got ready in web-release/. The layout and the machine's name are
// package install's (4rtofl/Gasho.Hub#212): the tests wait for it.

namespace Gasho.Hub.Tests.WebRelease;

using System.Formats.Tar;
using System.IO.Compression;
using System.Runtime.Versioning;
using System.Security.Cryptography;
using System.Text;
using Gasho.Hub.Go;
using Gasho.Hub.Install;
using Gasho.Hub.Json;
using Gasho.Hub.WebRelease;
using Microsoft.AspNetCore.Http;

[Collection(EnvCollection.Name)]
[UnsupportedOSPlatform("windows")]
public sealed class WebReleaseTests : IAsyncDisposable
{
    readonly T t = new();
    readonly List<TestServer> servers = [];

    public async ValueTask DisposeAsync()
    {
        foreach (var s in servers)
        {
            await s.DisposeAsync();
        }
        t.Dispose();
    }

    static CancellationToken ct => TestContext.Current.CancellationToken;

    internal static void fake(T t, string mode, string v)
    {
        t.Setenv("FAKE_GASHO_WEB", mode);
        t.Setenv("FAKE_GASHO_WEB_VERSION", v);
    }

    /// <summary>A release of the fake gasho-web: the test binary as gasho-web, and web/index.html (unless noWeb).
    /// </summary>
    internal static byte[] tarball(bool noWeb)
    {
        var b = new MemoryStream();
        using (var gz = new GZipStream(b, CompressionLevel.Fastest, leaveOpen: true))
        using (var tw = new TarWriter(gz, TarEntryFormat.Pax, leaveOpen: true))
        {
            void add(string name, UnixFileMode mode, byte[] data) =>
                tw.WriteEntry(new PaxTarEntry(TarEntryType.RegularFile, name) { Mode = mode, DataStream = new MemoryStream(data) });
            add("gasho-web", (UnixFileMode)0b111_101_101, Encoding.UTF8.GetBytes(FakeGashoWeb.Script()));
            if (!noWeb)
            {
                tw.WriteEntry(new PaxTarEntry(TarEntryType.Directory, "web/") { Mode = (UnixFileMode)0b111_101_101 });
                add("web/index.html", (UnixFileMode)0b110_100_100, "<!doctype html>"u8.ToArray());
            }
        }
        return b.ToArray();
    }

    /// <summary>Serves gasho-web v (the tarball given) as gasho.4rtofl.org/web does; null serves no release (404).
    /// </summary>
    async Task<string> releases(string v, byte[]? data)
    {
        string file = "gasho-web-" + install.Machine() + ".tar.gz";
        string sum = data is null ? "" : Convert.ToHexStringLower(SHA256.HashData(data));
        var s = await TestServer.Start(async c =>
        {
            string path = c.Request.Path.Value ?? "";
            if (data is null)
            {
                c.Response.StatusCode = StatusCodes.Status404NotFound;
            }
            else if (path == "/latest.json")
            {
                var platforms = new Dictionary<string, object?>
                {
                    [install.Machine()] = new Dictionary<string, object?> { ["file"] = file, ["sha256"] = sum, ["size"] = data.Length },
                };
                await c.Response.WriteAsync(json.StringifyString(new Dictionary<string, object?> { ["version"] = v, ["platforms"] = platforms }) + "\n");
            }
            else if (path == "/" + v + "/" + file)
            {
                await c.Response.Body.WriteAsync(data);
            }
            else
            {
                c.Response.StatusCode = StatusCodes.Status404NotFound;
            }
        });
        servers.Add(s);
        return s.URL;
    }

    install.Layout layout()
    {
        // gasho-web reads its web.env from here: none.
        t.Setenv("GASHO_WEB_ENV", "off");
        return install.LayoutIn(t.TempDir());
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestTheLatestGashoWebIsPutInWebReleaseOnceItStarts()
    {
        var l = layout();
        fake(t, "gashoenv", "1.0.0");
        // The Gasho server's settings and the service's marks are not passed on.
        t.Setenv("GASHO_HUB_PORT", "7740");
        t.Setenv("INVOCATION_ID", "x");
        t.Setenv("GASHO_HUB_LAUNCHER", "1");
        // One left by an update before is replaced.
        Directory.CreateDirectory(Path.Combine(webrelease.Dir(l), "0.9.0", "web"));
        var p = await webrelease.Prepare(l, await releases("1.0.0", tarball(false)), ct);
        Assert.Equal("1.0.0", p.Version);
        Assert.Equal(Path.Combine(webrelease.Dir(l), "1.0.0"), p.Dir);
        Assert.Single(Directory.EnumerateFileSystemEntries(webrelease.Dir(l)));
        Assert.Equal(p, webrelease.Find(l));
    }

    [Theory(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    [InlineData("no release", "ok", "1.0.0", null, "gasho-web のリリースがまだありません")]
    [InlineData("no screen", "ok", "1.0.0", true, "gasho-web 1.0.0 の tarball に、gasho-web と web/index.html がそろっていません。")]
    [InlineData("another version", "ok", "1.0.1", false, "取ってきた gasho-web が 1.0.0 ではなく 1.0.1 でした。")]
    [InlineData("ends at once", "exits", "1.0.0", false, "gasho-web 1.0.0 が起動してすぐ止まりました")]
    public async Task TestNothingIsLeftInWebReleaseWhenGashoWebIsNotReady(string name, string mode, string said, bool? noWeb, string want)
    {
        _ = name;
        var l = layout();
        fake(t, mode, said);
        var err = await Assert.ThrowsAsync<GoError>(async () => await webrelease.Prepare(l, await releases("1.0.0", noWeb is { } n ? tarball(n) : null), ct));
        Assert.Contains(want, err.Message, StringComparison.Ordinal);
        Assert.False(Directory.Exists(webrelease.Dir(l)) || File.Exists(webrelease.Dir(l)), "web-release/ is left");
        Assert.Null(webrelease.Find(l));
    }

    [Fact(Skip = "waits for 4rtofl/Gasho.Hub#212")]
    public async Task TestAGashoWebThatDoesNotAnswerIsNotReady()
    {
        var was = webrelease.StartTimeout;
        webrelease.StartTimeout = TimeSpan.FromSeconds(2);
        try
        {
            var l = layout();
            fake(t, "silent", "1.0.0");
            var err = await Assert.ThrowsAsync<GoError>(async () => await webrelease.Prepare(l, await releases("1.0.0", tarball(false)), ct));
            Assert.Contains("に答えませんでした（HTTP 404）", err.Message, StringComparison.Ordinal);
        }
        finally
        {
            webrelease.StartTimeout = was;
        }
    }
}
