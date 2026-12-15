// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/tgz/tgz_test.go.

namespace Gasho.Hub.Tests.Tgz;

using System.Diagnostics;
using System.IO.Compression;
using System.Text;
using Gasho.Hub.Tgz;

public sealed class TgzTests : IDisposable
{
    const int block = 512;

    readonly T t = new();

    public void Dispose() => t.Dispose();

    static byte[] header(string name, byte kind, int size)
    {
        var h = new byte[block];
        Encoding.UTF8.GetBytes(name).CopyTo(h, 0);
        "0000644"u8.CopyTo(h.AsSpan(100));
        Encoding.ASCII.GetBytes(Convert.ToString(size, 8).PadLeft(11, '0')).CopyTo(h, 124);
        h[156] = kind;
        "ustar"u8.CopyTo(h.AsSpan(257));
        ulong sum = 0;
        for (int i = 0; i < h.Length; i++)
        {
            sum += i is >= 148 and < 156 ? 0x20u : h[i];
        }
        Encoding.ASCII.GetBytes(Convert.ToString((long)sum, 8).PadLeft(6, '0') + "\0").CopyTo(h, 148);
        return h;
    }

    record struct entry(string Name, byte Kind, byte[]? Data);

    static byte[] gz(byte[] tar)
    {
        var b = new MemoryStream();
        using (var w = new GZipStream(b, CompressionLevel.Optimal, leaveOpen: true))
        {
            w.Write(tar);
        }
        return b.ToArray();
    }

    static byte[] tgzOf(params entry[] entries)
    {
        var tar = new List<byte>();
        foreach (var e in entries)
        {
            byte[] data = e.Data ?? [];
            tar.AddRange(header(e.Name, e.Kind, data.Length));
            tar.AddRange(data);
            tar.AddRange(new byte[(block - data.Length % block) % block]);
        }
        tar.AddRange(new byte[2 * block]);
        return gz([.. tar]);
    }

    static byte[] pax(params (string Key, string Value)[] records)
    {
        var output = new StringBuilder();
        foreach (var (key, value) in records)
        {
            string body = $" {key}={value}\n";
            int bodyLen = Encoding.UTF8.GetByteCount(body);
            int n = bodyLen + 1;
            while (n.ToString(System.Globalization.CultureInfo.InvariantCulture).Length + bodyLen != n)
            {
                n = n.ToString(System.Globalization.CultureInfo.InvariantCulture).Length + bodyLen;
            }
            output.Append(n.ToString(System.Globalization.CultureInfo.InvariantCulture)).Append(body);
        }
        return Encoding.UTF8.GetBytes(output.ToString());
    }

    static readonly tgz.Limits limits = new() { MaxBytes = 1024 * 1024, MaxFiles = 50 };

    static byte[] bytes(string s) => Encoding.UTF8.GetBytes(s);

    // apps/hub/test/catalog.test.ts:61 (4rtofl/Gasho.Legacy 3cbef57); src/tar.rs.
    [Fact]
    public void TestReadReadsFilesAndFoldersAndRefusesLinksOddPathsAndArchivesOverTheLimits()
    {
        var a = tgz.Read(tgzOf(
            new("./", (byte)'5', null),
            new("./assets/", (byte)'5', null),
            new("./web.js", (byte)'0', bytes("export {}")),
            new("./assets/a.js", (byte)'0', bytes("a"))), limits);
        Assert.True(a.Dirs.SequenceEqual(["assets"]), $"dirs {string.Join(",", a.Dirs)}");
        Assert.True(a.Files.Count == 2 && a.Files[0].Path == "web.js" && Encoding.UTF8.GetString(a.Files[0].Data) == "export {}" &&
            a.Files[1].Path == "assets/a.js" && Encoding.UTF8.GetString(a.Files[1].Data) == "a", $"files {string.Join(",", a.Files.Select(f => f.Path))}");
        // A long name in a pax header.
        string longName = new string('d', 120) + "/x.js";
        a = tgz.Read(tgzOf(new entry("PaxHeader", (byte)'x', pax(("path", longName))), new("short", (byte)'0', bytes("x"))), limits);
        Assert.Equal(longName, a.Files[0].Path);

        void has(byte[] data, string part)
        {
            var err = Assert.ThrowsAny<GoError>(() => tgz.Read(data, limits));
            Assert.True(err.Message.Contains(part, StringComparison.Ordinal), $"{err.Message} should say {part}");
        }
        has(tgzOf(new entry("/etc/passwd", (byte)'0', bytes("x"))), "パス");
        has(tgzOf(new entry("../up.js", (byte)'0', bytes("x"))), "パス");
        has(tgzOf(new entry("a/../../b", (byte)'0', bytes("x"))), "パス");
        has(tgzOf(new entry("link", (byte)'2', null)), "リンク");
        has(tgzOf(new entry("hard", (byte)'1', null)), "リンク");
        has(tgzOf(new entry("fifo", (byte)'6', null)), "ふつうのファイル");
        has(tgzOf(new entry("a.js", (byte)'0', bytes("1")), new("a.js", (byte)'0', bytes("2"))), "2回");
        has(tgzOf(new entry("a", (byte)'0', bytes("1")), new("a/b", (byte)'0', bytes("2"))), "同じ名前");
        has(tgzOf(new entry("big", (byte)'0', new byte[limits.MaxBytes + 1])), "大きすぎ");
        var many = new List<entry>();
        for (int i = 0; i <= limits.MaxFiles; i++)
        {
            many.Add(new($"f{i}", (byte)'0', bytes("x")));
        }
        has(tgzOf([.. many]), "多すぎ");
        has(bytes("not gzip"), "gzip");
        // The checksum no longer fits.
        byte[] broken = header("a.js", (byte)'0', 1);
        broken[0] = (byte)'b';
        has(gz([.. broken, .. new byte[3 * block]]), "壊れて");
    }

    [Fact]
    public void TestTheMessagesOfWhatIsRefused()
    {
        var small = new tgz.Limits { MaxBytes = 1000, MaxFiles = 10 };
        foreach (var (data, want) in new (byte[] Data, string Want)[]
        {
            (tgzOf(new entry("x", (byte)'2', null)), "アーカイブにリンクがあります（x）。"),
            (tgzOf(new entry("../x", (byte)'0', null)), "展開できないパスがあります（../x）。"),
            (bytes("nope"), "gzip のファイルとして読めません。"),
            (tgzOf(new entry("a", (byte)'0', bytes("1")), new("a/b", (byte)'0', bytes("2"))), "ファイルとフォルダーが同じ名前です（a）。"),
        })
        {
            var err = Assert.ThrowsAny<GoError>(() => tgz.Read(data, small));
            Assert.Equal(want, err.Message);
        }
    }

    // apps/hub/test/catalog.test.ts:91 (4rtofl/Gasho.Legacy 3cbef57): what tar makes of a dist folder.
    // Skipped without tar.
    [Fact]
    public void TestReadReadsWhatTarMakesOfADistFolder()
    {
        string? tar = (Environment.GetEnvironmentVariable("PATH") ?? "").Split(':')
            .Select(d => Path.Combine(d, "tar")).FirstOrDefault(System.IO.File.Exists);
        if (tar is null)
        {
            Assert.Skip("no tar");
        }
        string dir = t.TempDir();
        string longName = new string('n', 110) + ".js";
        string dist = Path.Combine(dir, "dist");
        Directory.CreateDirectory(Path.Combine(dist, "assets"));
        System.IO.File.WriteAllText(Path.Combine(dist, "gasho-plugin.json"), "{}");
        System.IO.File.WriteAllText(Path.Combine(dist, "assets", longName), "chunk");
        string output = Path.Combine(dir, "p.tgz");
        var start = new ProcessStartInfo(tar) { RedirectStandardOutput = true, RedirectStandardError = true };
        foreach (var arg in (string[])["-czf", output, "-C", dist, "."])
        {
            start.ArgumentList.Add(arg);
        }
        // Without COPYFILE_DISABLE, macOS's tar adds the files' extended attributes as "._" files.
        start.Environment["COPYFILE_DISABLE"] = "1";
        using (var p = Process.Start(start)!)
        {
            string said = p.StandardOutput.ReadToEnd() + p.StandardError.ReadToEnd();
            p.WaitForExit();
            Assert.True(p.ExitCode == 0, $"{p.ExitCode}: {said}");
        }
        var a = tgz.Read(System.IO.File.ReadAllBytes(output), limits);
        var files = a.Files.Select(f => f.Path).Order(StringComparer.Ordinal).ToList();
        Assert.Equal(["assets/" + longName, "gasho-plugin.json"], files);
    }
}
