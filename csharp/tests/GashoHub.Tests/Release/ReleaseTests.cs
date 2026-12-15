// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/release/release_test.go.

namespace Gasho.Hub.Tests.Release;

using System.Formats.Tar;
using System.IO.Compression;
using System.Runtime.Versioning;
using System.Security.Cryptography;
using Gasho.Hub.Go;
using Gasho.Hub.Release;
using Microsoft.AspNetCore.Http;

[UnsupportedOSPlatform("windows")]
public sealed class ReleaseTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    static CancellationToken ct => TestContext.Current.CancellationToken;

    [Fact]
    public void TestAManifestSaysItsVersionAndPlainFilesOnly()
    {
        string sha = new('a', 64);
        var m = release.ParseManifest(@"{""version"":""1.0.1"",""platforms"":{""linux-x64"":{""file"":""gasho-hub-linux-x64.tar.gz"",""sha256"":""" + sha + @""",""size"":10}}}", "1.0.1");
        Assert.Equal(new release.Asset { File = "gasho-hub-linux-x64.tar.gz", SHA256 = sha, Size = 10 }, m.Platforms["linux-x64"]);
        foreach (var (text, want) in new Dictionary<string, string>
        {
            ["{"] = "manifest.json が JSON ではありません",
            [@"{""version"":""latest""}"] = "manifest.json に版がありません。",
            [@"{""version"":""1.0.2""}"] = "manifest.json の版が 1.0.1 ではなく 1.0.2 でした。",
            [@"{""version"":""1.0.1"",""platforms"":{""x"":{""file"":""../x"",""sha256"":""" + sha + @""",""size"":1}}}"] = "manifest.json の x の書き方が正しくありません。",
            [@"{""version"":""1.0.1"",""platforms"":{""x"":{""file"":""x"",""sha256"":""ABC"",""size"":1}}}"] = "manifest.json の x の書き方が正しくありません。",
            [@"{""version"":""1.0.1"",""platforms"":{""x"":{""file"":""x"",""sha256"":""" + sha + @""",""size"":1.5}}}"] = "manifest.json の x の書き方が正しくありません。",
            [@"{""version"":""1.0.1"",""platforms"":{""x"":{""file"":""x"",""sha256"":""" + sha + @""",""size"":0}}}"] = "manifest.json の x の書き方が正しくありません。",
            [@"{""version"":""1.0.1"",""gashoWeb"":""yes""}"] = "manifest.json の gashoWeb の書き方が正しくありません。",
        })
        {
            var err = Assert.Throws<GoError>(() => release.ParseManifest(text, "1.0.1"));
            Assert.StartsWith(want, err.Message, StringComparison.Ordinal);
        }
    }

    [Fact]
    public void TestAManifestSaysWhetherTheReleaseMovesToGashoWeb()
    {
        foreach (var (text, want) in new Dictionary<string, bool>
        {
            [@"{""version"":""1.2.0"",""gashoWeb"":true}"] = true,
            [@"{""version"":""1.2.0"",""gashoWeb"":false}"] = false,
            [@"{""version"":""1.2.0"",""gashoWeb"":null}"] = false,
            [@"{""version"":""1.2.0""}"] = false,
        })
        {
            Assert.Equal(want, release.ParseManifest(text, "1.2.0").GashoWeb);
        }
    }

    [Fact]
    public async Task TestADownloadIsCheckedAgainstItsSizeAndSHA256()
    {
        byte[] body = "the tarball"u8.ToArray();
        await using var srv = await TestServer.Start(async c =>
        {
            if (c.Request.Path == "/latest.json")
            {
                c.Response.StatusCode = StatusCodes.Status404NotFound;
                return;
            }
            await c.Response.Body.WriteAsync(body);
        });
        var good = new release.Asset { File = "t", SHA256 = Convert.ToHexStringLower(SHA256.HashData(body)), Size = body.Length };
        string dir = t.TempDir();
        await release.Download(srv.URL + "/t", good, Path.Combine(dir, "1"), ct);
        var cases = new (release.Asset A, string Want)[]
        {
            (new release.Asset { SHA256 = good.SHA256, Size = good.Size - 1 }, "より大きいので、やめました。"),
            (new release.Asset { SHA256 = good.SHA256, Size = good.Size + 1 }, "と合いません。"),
            (new release.Asset { SHA256 = new string('0', 64), Size = good.Size }, "の SHA-256 が manifest.json と合いません"),
        };
        for (int i = 0; i < cases.Length; i++)
        {
            var err = await Assert.ThrowsAsync<GoError>(() => release.Download(srv.URL + "/t", cases[i].A, Path.Combine(dir, ((char)('a' + i)).ToString()), ct));
            Assert.Contains(cases[i].Want, err.Message, StringComparison.Ordinal);
        }
        // No latest release yet (pre-releases only).
        Assert.Equal("", await release.LatestVersion(srv.URL, ct));
    }

    record struct header(string Name, TarEntryType Type, UnixFileMode Mode = 0, int Size = 0, string Linkname = "");

    string tgz(params header[] headers)
    {
        var b = new MemoryStream();
        using (var gz = new GZipStream(b, CompressionLevel.Fastest, leaveOpen: true))
        using (var w = new TarWriter(gz, TarEntryFormat.Pax, leaveOpen: true))
        {
            foreach (var h in headers)
            {
                var e = new PaxTarEntry(h.Type, h.Name) { Mode = h.Mode };
                if (h.Type == TarEntryType.SymbolicLink)
                {
                    e.LinkName = h.Linkname;
                }
                if (h.Size > 0)
                {
                    e.DataStream = new MemoryStream(Enumerable.Repeat((byte)'x', h.Size).ToArray());
                }
                w.WriteEntry(e);
            }
        }
        string file = Path.Combine(t.TempDir(), "t.tar.gz");
        File.WriteAllBytes(file, b.ToArray());
        return file;
    }

    [Fact]
    public void TestAnUnpackStaysInItsFolder()
    {
        const UnixFileMode m755 = (UnixFileMode)0b111_101_101;
        const UnixFileMode m644 = (UnixFileMode)0b110_100_100;
        string into = t.TempDir();
        release.Unpack(tgz(
            new header("web/", TarEntryType.Directory, m755),
            new header("web/index.html", TarEntryType.RegularFile, m644, 3),
            new header("gasho-hub", TarEntryType.RegularFile, m755, 1),
            new header("web/latest", TarEntryType.SymbolicLink, Linkname: "index.html")), into);
        Assert.Equal(m755, File.GetUnixFileMode(Path.Combine(into, "gasho-hub")));
        foreach (var h in new[]
        {
            new header("../x", TarEntryType.RegularFile, Size: 1),
            new header("/x", TarEntryType.RegularFile, Size: 1),
            new header("l", TarEntryType.SymbolicLink, Linkname: "../../x"),
            new header("f", TarEntryType.Fifo),
        })
        {
            Assert.Throws<GoError>(() => release.Unpack(tgz(h), t.TempDir()));
        }
        // Through a link it made, out of the folder.
        string @out = t.TempDir();
        Assert.Throws<GoError>(() => release.Unpack(tgz(
            new header("d", TarEntryType.SymbolicLink, Linkname: "."),
            new header("d/x", TarEntryType.RegularFile, Size: 1)), @out));
    }
}
