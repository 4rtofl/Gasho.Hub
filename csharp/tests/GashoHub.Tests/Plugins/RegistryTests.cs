// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/plugins/registry_test.go.

namespace Gasho.Hub.Tests.Plugins;

using Gasho.Hub.App;
using Gasho.Hub.Db;
using Gasho.Hub.Json;
using Gasho.Hub.Plugins;
using static Gasho.Hub.Plugins.plugins;
using static Gasho.Hub.Tests.Plugins.ManifestTests;

public sealed class RegistryTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    internal static void write(string dir, Dictionary<string, string> files)
    {
        foreach (var (rel, data) in files)
        {
            string file = Path.Combine(dir, rel);
            Directory.CreateDirectory(Path.GetDirectoryName(file)!);
            System.IO.File.WriteAllBytes(file, utf8.Encode(data));
        }
    }

    internal static Dictionary<string, string> hello() => new()
    {
        ["gasho-plugin.json"] = manifest,
        ["web.js"] = "export default {}",
        ["web.css"] = "body {}",
        ["daemon.js"] = "module.exports = {}",
    };

    static CancellationToken ct => TestContext.Current.CancellationToken;

    [Fact]
    public void TestTheRegistryReadsThePluginsAndKeepsTheirVersions()
    {
        string root = t.TempDir();
        string dir = Path.Combine(root, "plugins"), cache = Path.Combine(root, "cache");
        write(Path.Combine(dir, "hello"), hello());
        write(Path.Combine(dir, "broken"), new() { ["gasho-plugin.json"] = "{" });
        write(Path.Combine(dir, ".hello-new-1234"), hello());
        string dev = Path.Combine(root, "dev", "theme");
        write(dev, new() { ["gasho-plugin.json"] = """{"id":"theme","name":"T","version":"0.1.0","api":"1.6","theme":{"background":"#000"}}""" });
        Directory.CreateSymbolicLink(Path.Combine(dir, "theme"), dev);
        Directory.CreateSymbolicLink(Path.Combine(dir, "gone"), Path.Combine(root, "nowhere"));
        var r = NewRegistry(dir, cache);
        r.Quiet = true;
        var (changes, stop) = r.Subscribe();
        try
        {
            r.Scan();
            Assert.True(changes.TryRead(out _), "no change said");
            var entries = r.Entries();
            Assert.Equal("broken,gone,hello,theme", string.Join(',', entries.Select(e => e.ID)));
            var e = entries[0];
            Assert.True(e.Error == "gasho-plugin.json を JSON として読めません。" && e.Revision is null && !e.Dev, $"broken {e}");
            e = entries[1];
            Assert.True(e.Error == "リンク先のフォルダーがありません。" && e.Dev, $"gone {e}");
            var h = entries[2];
            Assert.True(h.Error == "" && !h.Dev && h.Revision is not null && h.Revision.Hash.Length == 16, $"hello {h}");
            Assert.True(entries[3].Dev && entries[3].Revision is not null, $"theme {entries[3]}");
            Assert.Equal(Path.Combine(cache, "hello", h.Revision!.Hash, "web.js"), r.FilePath("hello", h.Revision.Hash, "web.js"));
            Assert.Null(r.FilePath("hello", h.Revision.Hash, "../x"));
            Assert.Equal("module.exports = {}", r.DaemonCode("hello", h.Revision.Hash));
            ulong gen = r.Generation();

            // Nothing changed: no change is said.
            r.Scan();
            Assert.True(r.Generation() == gen && !changes.TryPeek(out _), "changed");

            // Newer files that fail the checks: the version in use stays, with the error.
            write(Path.Combine(dir, "hello"), new() { ["gasho-plugin.json"] = replaceOnce(manifest, "\"1.0.0\"", "\"1\"") });
            r.Scan();
            var got = r.Get("hello")!.Value;
            Assert.True(got.Revision is not null && got.Revision.Hash == h.Revision.Hash && got.Error.StartsWith("新しい版に問題があります：version", StringComparison.Ordinal), $"{got}");

            // A new version, and the plugin removed: its copies go too.
            write(Path.Combine(dir, "hello"), new() { ["gasho-plugin.json"] = replaceOnce(manifest, "\"1.0.0\"", "\"1.0.1\"") });
            r.Scan();
            got = r.Get("hello")!.Value;
            Assert.True(got.Error == "" && got.Revision!.Hash != h.Revision.Hash, $"{got}");
            Assert.Equal("1.0.1", got.Revision.Manifest!.Get("version").Value);
            Directory.Delete(Path.Combine(dir, "hello"), recursive: true);
            r.Scan();
            Assert.Null(r.Get("hello"));
            Assert.False(Path.Exists(Path.Combine(cache, "hello")), "copies left");
        }
        finally
        {
            stop();
        }
    }

    static string replaceOnce(string s, string old, string with)
    {
        int i = s.IndexOf(old, StringComparison.Ordinal);
        return s[..i] + with + s[(i + old.Length)..];
    }

    [Fact]
    public void TestOnlyTheNewestVersionsAreKept()
    {
        string cache = t.TempDir();
        string last = "";
        for (int i = 0; i < 7; i++)
        {
            string hash = new((char)('0' + i), 16);
            keep(cache, "hello", hash, [new plugins.File { Rel = "x.js", Data = [(byte)i] }]);
            var old = DateTime.UtcNow.AddMinutes(i - 10);
            Directory.SetLastAccessTimeUtc(Path.Combine(cache, "hello", hash), old);
            Directory.SetLastWriteTimeUtc(Path.Combine(cache, "hello", hash), old);
            last = hash;
        }
        Assert.Equal(keepVersions, Directory.GetFileSystemEntries(Path.Combine(cache, "hello")).Length);
        Assert.True(System.IO.File.Exists(Path.Combine(cache, "hello", last, "x.js")));
    }

    [Fact]
    public async Task TestTheRegistrySeesAChange()
    {
        string root = t.TempDir();
        string dir = Path.Combine(root, "plugins");
        var r = NewRegistry(dir, Path.Combine(root, "cache"));
        r.Quiet = true;
        using var cancel = new CancellationTokenSource();
        r.Start(cancel.Token);
        var (changes, stop) = r.Subscribe();
        try
        {
            write(Path.Combine(dir, "hello"), hello());
            using var limit = CancellationTokenSource.CreateLinkedTokenSource(ct);
            limit.CancelAfter(TimeSpan.FromSeconds(10));
            try
            {
                await changes.ReadAsync(limit.Token);
            }
            catch (OperationCanceledException) when (!ct.IsCancellationRequested)
            {
                Assert.Fail("not seen");
            }
            Assert.True(r.Get("hello") is not null, "not read");
        }
        finally
        {
            stop();
            cancel.Cancel();
        }
    }

    // A plugin being developed is a link to its folder: a change deep in that folder, in a folder made after the start,
    // is seen, and so is the link pointed at another folder (what the Rust gasho-hub's notify watches).
    [Fact]
    public async Task TestTheRegistrySeesChangesUnderALinkedFolderAndOfTheLink()
    {
        // The real path: macOS's temporary folders are under a link (/var → /private/var).
        string root = filepath.EvalSymlinks(t.TempDir());
        string dir = Path.Combine(root, "plugins");
        string work = Path.Combine(root, "work", "hello");
        write(work, hello());
        Directory.CreateDirectory(dir);
        Directory.CreateSymbolicLink(Path.Combine(dir, "hello"), work);
        var r = NewRegistry(dir, Path.Combine(root, "cache"));
        r.Quiet = true;
        using var cancel = new CancellationTokenSource();
        r.Start(cancel.Token);
        string hash()
        {
            var e = r.Get("hello");
            Assert.True(e is { Revision: not null }, $"not read: {e}");
            return e!.Value.Revision!.Hash;
        }
        var (changes, stop) = r.Subscribe();
        try
        {
            // seen waits until a change makes done true (a change may come in steps: the link taken away, then made
            // again).
            async Task seen(string what, Func<Entry, bool> done)
            {
                using var limit = CancellationTokenSource.CreateLinkedTokenSource(ct);
                limit.CancelAfter(TimeSpan.FromSeconds(10));
                while (true)
                {
                    if (r.Get("hello") is { } e && done(e))
                    {
                        return;
                    }
                    try
                    {
                        await changes.ReadAsync(limit.Token);
                    }
                    catch (OperationCanceledException) when (!ct.IsCancellationRequested)
                    {
                        Assert.Fail($"{what}: not seen ({r.Get("hello")})");
                    }
                }
            }
            static Func<Entry, bool> other(string hash) => e => e.Revision is not null && e.Revision.Hash != hash;
            string first = hash();
            // As a build does, gasho-plugin.json is written last (until then the build is not done: Building).
            void build(string rel, string data)
            {
                write(work, new() { [rel] = data });
                Thread.Sleep(10);
                write(work, new() { ["gasho-plugin.json"] = manifest });
            }
            build("assets/deep/x.js", "1");
            await seen("a file in a new folder", other(first));
            string second = hash();
            // Only the file deep down changes (older than gasho-plugin.json, so not a build under way): seen only if
            // that folder, made after the start, is watched.
            string deep = Path.Combine(work, "assets", "deep", "x.js");
            write(work, new() { ["assets/deep/x.js"] = "22" });
            var past = DateTime.UtcNow.AddHours(-1);
            System.IO.File.SetLastAccessTimeUtc(deep, past);
            System.IO.File.SetLastWriteTimeUtc(deep, past);
            await seen("a file changed in that folder", other(second));
            string third = hash();
            string elsewhere = Path.Combine(root, "other", "hello");
            write(elsewhere, hello());
            write(elsewhere, new() { ["web.css"] = "body { color: red }" });
            // gasho-plugin.json last, as a build writes it: a file newer than it (by more than 1 ms, as on a slow
            // machine) would be a build under way, and the version before would stay.
            write(elsewhere, new() { ["gasho-plugin.json"] = manifest });
            string link = Path.Combine(dir, "hello");
            System.IO.File.Delete(link);
            Directory.CreateSymbolicLink(link, elsewhere);
            await seen("the link pointed elsewhere", other(third));
            var after = r.Get("hello");
            Assert.True(after is { Revision: not null } && after.Value.Revision!.Dir.StartsWith(root, StringComparison.Ordinal), $"after the link changed: {after}");
        }
        finally
        {
            stop();
            cancel.Cancel();
        }
    }

    /// <summary>A hub.db with its tables, as gasho-hub makes it.</summary>
    internal static app.App hubDB(T t)
    {
        var a = app.New(Path.Combine(t.TempDir(), "hub.db"));
        app.Migrate(a);
        return a;
    }

    [Fact]
    public void TestBrowsersSeeThePluginsWithTheirStateSettingsAndDaemonParts()
    {
        using var a = hubDB(t);
        var ctx = a.DB;
        string root = t.TempDir();
        string dir = Path.Combine(root, "plugins");
        write(Path.Combine(dir, "hello"), hello());
        write(Path.Combine(dir, "broken"), new() { ["x"] = "y" });
        var r = NewRegistry(dir, Path.Combine(root, "cache"));
        r.Quiet = true;
        r.Scan();
        foreach (string q in (string[])[
            """INSERT INTO plugins (id, enabled, machines) VALUES ('hello', 0, '"all"')""",
            "INSERT INTO plugin_settings (plugin, key, value) VALUES ('hello', 'interval', '5000'), ('hello', 'compact', 'true')",
            """INSERT INTO plugin_shared (plugin, key, value) VALUES ('hello', 'board', '{"b":1,"a":[2]}'), ('hello', 'bad', '{')""",
        ])
        {
            db.Exec(ctx, q);
        }
        var parsed = ParseStatus(json.RawMessage.Of("""{"type":"plugin.status","api":"1.21","plugins":[{"id":"hello","state":"failed","error":"boom"},{"id":"x","state":"weird"}]}"""));
        Assert.True(parsed is { Plugins.Count: 1 }, $"{parsed}");
        var status = parsed!.Value;
        Dictionary<string, DaemonState> daemon(Entry e, bool enabled) => new()
        {
            ["m1"] = DaemonStateOf(e, enabled, true, status),
            ["m2"] = DaemonStateOf(e, enabled, false, null),
            ["m3"] = DaemonStateOf(e, true, true, status),
            ["m4"] = DaemonStateOf(e, true, true, new DaemonStatus { API = "1.1" }),
        };
        string got = utf8.Decode(Infos(ctx, r.Entries(), daemon).Bytes);
        string hash = r.Get("hello")!.Value.Revision!.Hash;
        string want = "[{\"id\":\"broken\",\"manifest\":{\"id\":\"broken\",\"name\":\"broken\",\"version\":\"\",\"api\":\"\"},\"dev\":false,\"enabled\":true,\"values\":{},\"shared\":{},\"error\":\"gasho-plugin.json がありません。\"}," +
            "{\"id\":\"hello\",\"manifest\":" + compact(manifest) + ",\"dev\":false,\"enabled\":false,\"values\":{\"interval\":60},\"shared\":{\"board\":{\"b\":1,\"a\":[2]}},\"hash\":\"" + hash + "\"," +
            "\"web\":{\"js\":\"/plugins/hello/" + hash + "/web.js\",\"css\":\"/plugins/hello/" + hash + "/web.css\"}," +
            "\"daemon\":{\"m1\":{\"state\":\"off\"},\"m2\":{\"state\":\"offline\"},\"m3\":{\"state\":\"failed\",\"error\":\"boom\"},\"m4\":{\"state\":\"old\"}}}]";
        Assert.Equal(want, got);
        // With no working server, a daemon part's state is an empty object.
        got = utf8.Decode(Infos(ctx, r.Entries(), null).Bytes);
        Assert.Contains("\"daemon\":{}", got, StringComparison.Ordinal);
        var none = new Retained();
        Assert.Equal("[]", utf8.Decode(none.Events().Bytes));
        none.Put("p", "m", "a", json.RawMessage.Of("""{"topic":"x"}"""), "h1");
        none.Put("p", "m", "b", json.RawMessage.Of("""{"topic":"y"}"""), "h2");
        none.Put("p", "m", "c", json.RawMessage.Of("""{"topic":"c"}"""), "h1");
        none.Put("p", "m", "a", json.RawMessage.Of("""{"topic":"z"}"""), "h1");
        none.Delete((_, hash) => hash == "h2");
        // The newest of a topic is kept last.
        Assert.Equal("""[{"topic":"c"},{"topic":"z"}]""", utf8.Decode(none.Events().Bytes));
    }

    /// <summary>manifest as CheckManifest gives it: the same keys in the same order, written without spaces.</summary>
    static string compact(string s) =>
        text(CheckManifest(value(s), "", new(StringComparer.Ordinal) { ["gasho-plugin.json"] = true, ["web.js"] = true, ["web.css"] = true, ["daemon.js"] = true }));

    // The version of a plugin is the hash of its files.
    [Fact]
    public void TestTheVersionOfAPluginIsTheHashOfItsFiles()
    {
        string dir = Path.Combine(t.TempDir(), "hello");
        write(dir, new()
        {
            ["web.js"] = "export default {}",
            ["web.css"] = ".x{}",
            ["daemon.js"] = "export default { methods: {} }",
            ["gasho-plugin.json"] = compactJSON(manifest),
        });
        var read = ReadPluginFolder(dir, "hello");
        Assert.Equal("2dc772c712d89c11", read.Hash);
    }

    /// <summary>s as JSON.stringify writes it.</summary>
    static string compactJSON(string s) => text(Decode(utf8.Encode(s)));

    // A link pointed elsewhere is seen even when the system says nothing of it, as fsnotify on macOS (kqueue) does not:
    // the links of the plugins folder are read every linkPoll.
    [Fact]
    public async Task TestALinkPointedElsewhereIsSeenWithNoWordFromTheSystem()
    {
        string root = filepath.EvalSymlinks(t.TempDir());
        string dir = Path.Combine(root, "plugins");
        string first = Path.Combine(root, "a", "hello"), second = Path.Combine(root, "b", "hello");
        write(first, hello());
        write(second, hello());
        write(second, new() { ["web.css"] = "body { color: red }" });
        write(second, new() { ["gasho-plugin.json"] = manifest });
        Directory.CreateDirectory(dir);
        string link = Path.Combine(dir, "hello");
        Directory.CreateSymbolicLink(link, first);
        var r = NewRegistry(dir, Path.Combine(root, "cache"));
        r.Quiet = true;
        // No word from the system.
        r.noFsnotify = true;
        using var cancel = new CancellationTokenSource();
        try
        {
            r.Start(cancel.Token);
            var e = r.Get("hello");
            Assert.True(e is { Revision: not null }, $"not read: {e}");
            string before = e!.Value.Revision!.Hash;
            System.IO.File.Delete(link);
            Directory.CreateSymbolicLink(link, second);
            var limit = DateTime.UtcNow.AddSeconds(10);
            while (DateTime.UtcNow < limit)
            {
                if (r.Get("hello") is { Revision: { } revision } && revision.Hash != before)
                {
                    Assert.True(revision.Dir.StartsWith(Path.Combine(root, "b"), StringComparison.Ordinal) || revision.Dir.StartsWith(Path.Combine(root, "cache"), StringComparison.Ordinal), $"read from {revision.Dir}");
                    return;
                }
                await Task.Delay(50, ct);
            }
            Assert.Fail("the link pointed elsewhere was not seen");
        }
        finally
        {
            cancel.Cancel();
        }
    }
}
