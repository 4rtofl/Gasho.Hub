// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/catalog/catalog_test.go.

namespace Gasho.Hub.Tests.Catalog;

using System.Text.Json;
using System.Text.RegularExpressions;
using Gasho.Hub.Catalog;
using Gasho.Hub.Json;
using static Gasho.Hub.Catalog.catalog;

// TestAGhThatFailsIsSaidAsTheCommandLine sets TMPDIR.
[Collection(EnvCollection.Name)]
public sealed class CatalogTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    static CancellationToken ct => TestContext.Current.CancellationToken;

    [Fact]
    public void TestIDsAndVersions()
    {
        Assert.True(IsID("github-review") && !IsID("a") && !IsID("Abc"), "IsID");
        Assert.True(IsVersion("1.2.3") && IsVersion("1.2.3-beta.1") && !IsVersion("1.2") && !IsVersion("1.2.3-"), "IsVersion");
        Assert.True(isRepo("4rtofl/GashoPlugins") && !isRepo("nope") && !isRepo("a/b/c"), "isRepo");
    }

    static Parsed parse(object? raw) => Parse(json.Marshal(raw));

    static List<string> ids(Parsed p) => [.. p.Plugins.Select(e => e.ID)];

    static Dictionary<string, object?> map(params (string Key, object? Value)[] pairs)
    {
        var output = new Dictionary<string, object?>(StringComparer.Ordinal);
        foreach (var (k, v) in pairs)
        {
            output[k] = v;
        }
        return output;
    }

    [Fact]
    public void TestACatalogIsReadAndItsWrongEntriesLeftOut()
    {
        string sha = new('a', 64);
        var p = parse(map(
            ("plugins", new List<object?>
            {
                map(("id", "zen"), ("name", "Zen"), ("version", "1.0.0"), ("api", "1.2"), ("release", "zen-v1.0.0"), ("file", "zen-1.0.0.tgz"), ("sha256", sha), ("size", 10), ("genre", "fun")),
                map(("id", "B"), ("name", "x")),
                map(("id", "abc"), ("name", "A"), ("version", "1.0.0"), ("api", "1.2"), ("release", "abc-v1.0.0"), ("file", "abc-1.0.0.tgz"), ("sha256", sha), ("size", 10), ("daemon", true)),
            }),
            ("genres", new List<object?> { map(("id", "fun"), ("name", " Fun ")), 3 })));
        Assert.Equal(["abc", "zen"], ids(p));
        Assert.Equal([new Genre { ID = "fun", Name = "Fun" }], p.Genres);
        Assert.Equal(["a bad id (B)", "a bad genre (3)"], p.Skipped);
    }

    [Fact]
    public void TestGhProblems()
    {
        static GhError failed(string stderr) => new() { ExecMessage = "Command failed: gh x\n", Stderr = stderr };
        foreach (var (stderr, want) in new Dictionary<string, string>
        {
            [""] = "Command failed: gh x",
            ["HTTP 404: release not found"] = "リリースが見つかりません。",
            ["To get started, run: gh auth login"] = "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。",
            ["no assets match the file pattern\n"] = "リリースにファイルがありません。",
            ["something\nwent wrong here\n\n"] = "went wrong here",
        })
        {
            Assert.True(GhProblem(failed(stderr)) == want, $"\"{stderr}\": \"{GhProblem(failed(stderr))}\", want \"{want}\"");
        }
    }

    /// <summary>The entry of catalog.test.ts's release("1.0.0").</summary>
    static Dictionary<string, object?> good() => map(("id", "hello"), ("name", "Hello"), ("version", "1.0.0"), ("api", "1.0"), ("daemon", true), ("release", "hello-v1.0.0"),
        ("file", "hello-1.0.0.tgz"), ("sha256", string.Concat(Enumerable.Repeat("0123456789abcdef", 4))), ("size", 512));

    static Dictionary<string, object?> with(Dictionary<string, object?> @base, params (string Key, object? Value)[] extra)
    {
        var output = new Dictionary<string, object?>(@base, StringComparer.Ordinal);
        foreach (var (k, v) in extra)
        {
            output[k] = v;
        }
        return output;
    }

    // apps/hub/test/catalog.test.ts:173 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestParseCatalogKeepsTheRightEntriesAndNamesTheOthers()
    {
        var g = good();
        var p = parse(map(("plugins", new List<object?>
        {
            g,
            with(g, ("id", "x/y")),
            with(g, ("id", "other"), ("release", "evil")),
            with(g, ("sha256", "nope")),
            g,
        })));
        var want = new Entry
        {
            ID = "hello", Name = "Hello", Version = "1.0.0", API = "1.0", Daemon = true, Release = "hello-v1.0.0", File = "hello-1.0.0.tgz",
            SHA256 = string.Concat(Enumerable.Repeat("0123456789abcdef", 4)), Size = 512,
        };
        Assert.True(p.Plugins.Count == 1 && entryEqual(p.Plugins[0], want), $"plugins {utf8.Decode(json.Marshal(p.Plugins))}");
        Assert.True(p.Genres.Count == 0 && p.Skipped.Count == 3, $"genres {p.Genres.Count} skipped {string.Join("; ", p.Skipped)}");
        Assert.Throws<GoError>(() => Parse(utf8.Encode("""{"nope":true}""")));
        Assert.Equal("catalog.json を JSON として読めません。", Assert.Throws<GoError>(() => Parse(utf8.Encode("{"))).Message);
    }

    static bool entryEqual(Entry a, Entry b) => utf8.Decode(json.Marshal(a)) == utf8.Decode(json.Marshal(b));

    // apps/hub/test/catalog.test.ts:183 (4rtofl/Gasho.Legacy 3cbef57).
    [Fact]
    public void TestParseCatalogKeepsTheGenresInTheirOrderAndAPluginsGenreWhenItIsOfTheRightForm()
    {
        var g = good();
        var p = parse(map(
            ("genres", new List<object?>
            {
                map(("id", "integration"), ("name", " 連携 ")),
                map(("id", "Bad Id"), ("name", "x")),
                map(("id", "workflow"), ("name", "")),
                map(("id", "devtools"), ("name", "開発ツール")),
                map(("id", "integration"), ("name", "again")),
                "theme",
            }),
            ("plugins", new List<object?>
            {
                with(g, ("genre", "integration")),
                with(g, ("id", "odd"), ("release", "odd-v1.0.0"), ("file", "odd-1.0.0.tgz"), ("genre", "Not An Id")),
            })));
        Assert.Equal([new Genre { ID = "integration", Name = "連携" }, new Genre { ID = "devtools", Name = "開発ツール" }], p.Genres);
        Assert.True(p.Plugins.Count == 2 && p.Plugins[0].ID == "hello" && p.Plugins[0].Genre == "integration" && p.Plugins[1].ID == "odd" && p.Plugins[1].Genre == "",
            $"plugins {utf8.Decode(json.Marshal(p.Plugins))}");
        Assert.True(p.Skipped.Count == 3, string.Join("; ", p.Skipped));
    }

    static JsonElement got(Source s) => JsonDocument.Parse(s.Get().Bytes).RootElement;

    [Fact]
    public async Task TestABadRepoIsSaidAndNotRead()
    {
        var s = New("nope", "/bin/false");
        await s.Read(0, ct);
        var g = got(s);
        Assert.Equal("GASHO_PLUGIN_REPO（nope）は owner/name の形で書いてください。", g.GetProperty("error").GetString());
        Assert.Equal("nope", g.GetProperty("repo").GetString());
    }

    // What gasho-hub answers with GASHO_GH_BIN=/bin/false: a snapshot's catalog. (macOS has false in /usr/bin.)
    [Fact]
    public async Task TestAGhThatFailsIsSaidAsTheCommandLine()
    {
        t.Setenv("TMPDIR", "/tmp");
        string falseBin = "/bin/false";
        if (!Path.Exists(falseBin))
        {
            falseBin = "/usr/bin/false";
        }
        var s = New(DefaultPluginRepo, falseBin);
        var (changes, stop) = s.Subscribe();
        try
        {
            await s.Read(0, ct);
            Assert.True(changes.TryRead(out _), "no change said");
            var g = got(s);
            var re = new Regex("^Command failed: " + Regex.Escape(falseBin) + " release download catalog --repo 4rtofl/GashoPlugins --pattern catalog.json --output /tmp/gasho-catalog-[A-Za-z0-9]{6}/download$");
            Assert.True(re.IsMatch(g.GetProperty("error").GetString()!) && g.GetProperty("repo").GetString() == DefaultPluginRepo && g.EnumerateObject().Count() == 3, g.ToString());
            Assert.True(g.GetProperty("plugins") is { ValueKind: JsonValueKind.Array } list && list.GetArrayLength() == 0, g.ToString());
            // Tried just now: read again only when asked to with no wait.
            await s.Read(MaxAgeMs, ct);
            Assert.False(changes.TryPeek(out _), "read again within a minute of a failure");
        }
        finally
        {
            stop();
        }
    }

    [Fact]
    public async Task TestACatalogIsReadWithGh()
    {
        string dir = t.TempDir();
        string gh = Path.Combine(dir, "gh");
        string catalogJSON = """{"updatedAt":"2026-01-01","plugins":[{"id":"hello","name":"Hello","version":"1.0.0","api":"1.0","release":"hello-v1.0.0","file":"hello-1.0.0.tgz","sha256":""" + "\"" +
            string.Concat(Enumerable.Repeat("ab", 32)) + "\",\"size\":5}]}";
        string script = "#!/bin/sh\n[ \"$GH_PROMPT_DISABLED\" = 1 ] || exit 3\nwhile [ \"$1\" != --output ]; do shift; done\nprintf '%s' '" + catalogJSON + "' > \"$2\"\n";
        System.IO.File.WriteAllText(gh, script);
        if (!OperatingSystem.IsWindows())
        {
            System.IO.File.SetUnixFileMode(gh, (UnixFileMode)0b111_101_101);
        }
        var s = New("o/r", gh);
        await s.Read(0, ct);
        var st = s.State();
        Assert.True(st.Error == "" && !st.Loading && st.CheckedAt != 0 && st.UpdatedAt == "2026-01-01" && st.Plugins.Count == 1, utf8.Decode(json.Marshal(st)));
        Assert.True(s.Find("hello") is { Size: 5 }, $"find {s.Find("hello")}");
        Assert.Null(s.Find("other"));
        // Read less than MaxAgeMs ago: not read again.
        System.IO.File.Delete(gh);
        await s.Read(MaxAgeMs, ct);
        Assert.True(s.State().Error == "", "read again");
        await s.Read(0, ct);
        var after = s.State();
        Assert.True(after.Error.StartsWith("gh が見つかりません", StringComparison.Ordinal) && after.Plugins.Count == 1, $"a failure keeps the plugins: {utf8.Decode(json.Marshal(after))}");
    }
}
