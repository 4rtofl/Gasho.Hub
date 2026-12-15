// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/plugins/install_test.go.

namespace Gasho.Hub.Tests.Plugins;

using System.Formats.Tar;
using System.IO.Compression;
using System.Security.Cryptography;
using Gasho.Hub.Catalog;
using Gasho.Hub.Json;
using Gasho.Hub.Plugins;
using static Gasho.Hub.Plugins.plugins;
using static Gasho.Hub.Tests.Plugins.RegistryTests;

public sealed class InstallTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    static CancellationToken ct => TestContext.Current.CancellationToken;

    /// <summary>A plugin's release file (a .tgz of files) and its entry in the catalog.</summary>
    static (byte[] Data, catalog.Entry Entry) release(string id, string version, Dictionary<string, string> files)
    {
        var b = new MemoryStream();
        using (var zw = new GZipStream(b, CompressionLevel.Optimal, leaveOpen: true))
        using (var tw = new TarWriter(zw, TarEntryFormat.Ustar, leaveOpen: true))
        {
            foreach (string n in files.Keys.Order(StringComparer.Ordinal))
            {
                var entry = new UstarTarEntry(TarEntryType.RegularFile, "./" + n)
                {
                    Mode = UnixFileMode.UserRead | UnixFileMode.UserWrite | UnixFileMode.GroupRead | UnixFileMode.OtherRead,
                    DataStream = new MemoryStream(utf8.Encode(files[n])),
                };
                tw.WriteEntry(entry);
            }
        }
        byte[] data = b.ToArray();
        return (data, new catalog.Entry
        {
            ID = id,
            Name = "Hello",
            Version = version,
            API = "1.0",
            Daemon = true,
            Release = id + "-v" + version,
            File = id + "-" + version + ".tgz",
            SHA256 = Convert.ToHexStringLower(SHA256.HashData(data)),
            Size = data.Length,
        });
    }

    static Dictionary<string, string> helloRelease(string version) => new()
    {
        ["gasho-plugin.json"] = """{"id":"hello","name":"Hello","version":""" + utf8.Decode(json.Marshal(version)) + ""","api":"1.0","web":{"js":"web.js"}}""",
        ["web.js"] = "export default {}",
    };

    static List<string> dirNames(string dir) =>
        [.. new DirectoryInfo(dir).EnumerateFileSystemInfos().Select(i => i.Name).Order(StringComparer.Ordinal)];

    static string? error(Action f)
    {
        try
        {
            f();
            return null;
        }
        catch (GoError e)
        {
            return e.Message;
        }
    }

    [Fact]
    public void TestAReleaseIsInstalledOnlyWhenItIsWhatTheCatalogSays()
    {
        string dir = Path.Combine(t.TempDir(), "plugins");
        var (data, entry) = release("hello", "1.0.0", helloRelease("1.0.0"));
        var m = InstallRelease(dir, entry, data);
        Assert.Equal("1.0.0", m.Get("version").Value);
        Assert.Equal(["hello"], dirNames(dir));
        // Another version in place of it: the files are swapped, and nothing is left beside them.
        (data, entry) = release("hello", "1.1.0", helloRelease("1.1.0"));
        InstallRelease(dir, entry, data);
        Assert.Equal(["hello"], dirNames(dir));
        foreach (var (files, want) in new (Dictionary<string, string>, string)[]
        {
            (helloRelease("0.9.0"), "中身の版（0.9.0）がカタログ（1.2.0）と違います。"),
            (new() { ["gasho-plugin.json"] = """{"id":"other","name":"O","version":"1.2.0","api":"1.0","web":{"js":"web.js"}}""", ["web.js"] = "" }, "中身の id（other）がカタログ（hello）と違います。"),
            (new() { ["web.js"] = "" }, "gasho-plugin.json がありません。"),
        })
        {
            var (d, e) = release("hello", "1.2.0", files);
            Assert.Equal(want, error(() => InstallRelease(dir, e, d)));
        }
        Assert.NotNull(error(() => InstallRelease(dir, entry, utf8.Encode("not gzip"))));
        // What was refused left nothing behind, and the version installed stays.
        Assert.Equal(["hello"], dirNames(dir));
        var read = ReadPluginFolder(Path.Combine(dir, "hello"), "hello");
        Assert.Equal("1.1.0", read.Manifest!.Get("version").Value);
    }

    [Fact]
    public void TestRemovingALinkRemovesOnlyTheLink()
    {
        string root = t.TempDir();
        string dir = Path.Combine(root, "plugins");
        string dev = Path.Combine(root, "dev");
        write(dev, helloRelease("1.0.0"));
        write(Path.Combine(dir, "copy"), helloRelease("1.0.0"));
        Directory.CreateSymbolicLink(Path.Combine(dir, "hello"), dev);
        foreach (string id in (string[])["hello", "copy"])
        {
            Assert.True(RemovePluginFolder(dir, id), id);
        }
        foreach (string id in (string[])["hello", "../plugins", ".x", ""])
        {
            bool removed = false;
            try
            {
                removed = RemovePluginFolder(dir, id);
            }
            catch (GoError)
            {
            }
            Assert.False(removed, $"{id} removed");
        }
        Assert.Empty(dirNames(dir));
        Assert.Equal(["gasho-plugin.json", "web.js"], dirNames(dev));
    }

    /// <summary>A gh that serves the files of releases ("&lt;release&gt;/&lt;file&gt;" under the folder it gives) as
    /// gh release download does.</summary>
    (string Gh, Action<string, byte[]> Put) fakeGh()
    {
        string dir = t.TempDir();
        string store = Path.Combine(dir, "releases");
        string gh = Path.Combine(dir, "gh");
        string script = "#!/bin/sh\nif [ -f '" + store + "'/\"$3/$7\" ]; then cp '" + store + "'/\"$3/$7\" \"$9\"; else echo 'release not found' >&2; exit 1; fi\n";
        System.IO.File.WriteAllText(gh, script);
        if (!OperatingSystem.IsWindows())
        {
            System.IO.File.SetUnixFileMode(gh, (UnixFileMode)0b111_101_101);
        }
        return (gh, (name, data) =>
        {
            string file = Path.Combine(store, name);
            Directory.CreateDirectory(Path.GetDirectoryName(file)!);
            System.IO.File.WriteAllBytes(file, data);
        });
    }

    [Fact]
    public async Task TestPluginsAreAddedUpdatedAndRemovedFromTheCatalog()
    {
        using var a = hubDB(t);
        var ctx = a.DB;
        string root = t.TempDir();
        var r = NewRegistry(Path.Combine(root, "plugins"), Path.Combine(root, "cache"));
        r.Quiet = true;
        var (gh, put) = fakeGh();
        var (one, oneEntry) = release("hello", "1.0.0", helloRelease("1.0.0"));
        var (two, twoEntry) = release("hello", "1.1.0", helloRelease("1.1.0"));
        put(oneEntry.Release + "/" + oneEntry.File, one);
        put(twoEntry.Release + "/" + twoEntry.File, two);
        async Task<catalog.Source> setCatalog(params catalog.Entry[] entries)
        {
            put("catalog/catalog.json", json.Marshal(new Dictionary<string, object?> { ["plugins"] = entries.ToList() }));
            var s = catalog.New("o/plugins", gh);
            await s.Read(0, ct);
            return s;
        }
        var m = new Manager { Registry = r, Catalog = await setCatalog(oneEntry) };
        var audited = new List<string>();
        void audit(Dictionary<string, object?> e) => audited.Add((string)e["event"]! + " " + (string)e["summary"]!);
        async Task<string> @do(string kind, string id)
        {
            try
            {
                await m.Manage(ctx, kind, id, "dev-1", audit, ct);
                return "";
            }
            catch (GoError e)
            {
                return e.Message;
            }
        }
        // A state left behind does not keep it disabled.
        SetEnabled(ctx, "hello", false);
        Assert.Equal("", await @do("plugin.install", "hello"));
        Assert.True(r.Get("hello") is { Revision: not null }, $"installed: {r.Get("hello")}");
        Assert.True(Enabled(ctx, "hello"), "not enabled");
        foreach (var (kind, want) in new Dictionary<string, string>
        {
            ["plugin.install"] = "Hello はすでに入っています。",
            ["plugin.update"] = "カタログに 1.0.0 より新しい版はありません。",
        })
        {
            Assert.True(await @do(kind, "hello") == want, kind);
        }
        Assert.Equal("カタログにこのプラグインはありません。一覧を読み直してください。", await @do("plugin.install", "nope"));
        // The catalog says another sha256 than the file has.
        var bad = twoEntry;
        bad.SHA256 = new string('0', 64);
        m.Catalog = await setCatalog(bad);
        Assert.Equal("hello-1.1.0.tgz がカタログと合いません（大きさか SHA-256 が違います）。", await @do("plugin.update", "hello"));
        m.Catalog = await setCatalog(twoEntry);
        Assert.Equal("", await @do("plugin.update", "hello"));
        var gone = twoEntry;
        (gone.Version, gone.Release, gone.File) = ("1.2.0", "hello-v1.2.0", "hello-1.2.0.tgz");
        m.Catalog = await setCatalog(gone);
        Assert.Equal("リリース hello-v1.2.0 が見つかりません。カタログを読み直してください。", await @do("plugin.update", "hello"));
        SetSetting(ctx, "hello", "x", "1");
        Assert.Equal("", await @do("plugin.remove", "hello"));
        Assert.Equal("このプラグインは入っていません。", await @do("plugin.remove", "hello"));
        Assert.Equal("このプラグインは入っていません。", await @do("plugin.update", "hello"));
        Assert.Null(r.Get("hello"));
        var s = Settings(ctx, "hello");
        Assert.True(s.Len() == 0, $"settings kept: {string.Join(',', s.Keys())}");
        Assert.Equal([
            "Gasho:plugin.install Hello 1.0.0 (by dev-1)",
            "Gasho:plugin.update Hello 1.0.0 → 1.1.0 (by dev-1)",
            "Gasho:plugin.remove Hello (by dev-1)",
        ], audited);
    }

    [Fact]
    public void TestOneThemeIsEnabledAtATime()
    {
        using var a = hubDB(t);
        var ctx = a.DB;
        string root = t.TempDir();
        string dir = Path.Combine(root, "plugins");
        foreach (string id in (string[])["ayu-dark", "vscode-dark", "light"])
        {
            write(Path.Combine(dir, id), new() { ["gasho-plugin.json"] = "{\"id\":\"" + id + "\",\"name\":\"" + id + "\",\"version\":\"1.0.0\",\"api\":\"1.6\",\"theme\":{\"background\":\"#000\"}}" });
        }
        write(Path.Combine(dir, "hello"), hello());
        var r = NewRegistry(dir, Path.Combine(root, "cache"));
        r.Quiet = true;
        r.Scan();
        SetEnabled(ctx, "light", false);
        var events = DisableOtherThemes(ctx, r.Entries(), "vscode-dark", "VS", "d");
        Assert.True(events.Count == 1 && (string?)events[0]["summary"] == "ayu-dark [off]（VS に切り替え） (by d)", $"{events.Count}");
        foreach (var (id, want) in new Dictionary<string, bool> { ["ayu-dark"] = false, ["vscode-dark"] = true, ["light"] = false, ["hello"] = true })
        {
            Assert.True(Enabled(ctx, id) == want, id);
        }
    }

    [Fact]
    public void TestTheEventsKeptOfAPluginOnAWorkingServerAreAtMost32()
    {
        var r = new Retained();
        for (int i = 0; i < MaxRetained + 3; i++)
        {
            r.Put("p", "m1", strconv.Itoa(i), json.RawMessage.Of(strconv.Itoa(i)), "h");
        }
        r.Put("p", "m2", "x", json.RawMessage.Of("\"other machine\""), "h");
        var got = (List<object?>)Decode(r.Events().Bytes)!;
        Assert.True(got.Count == MaxRetained + 1 && got[0] is json.Number { Value: "3" } && got[MaxRetained - 1] is json.Number n && n.Value == strconv.Itoa(MaxRetained + 2) &&
            got[MaxRetained] is "other machine", utf8.Decode(r.Events().Bytes));
    }
}
