// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/headings_test.go: the headings of the sidebar's worktrees, through the relay. The parts the tests of
// the features of 4rtofl/Gasho.Hub#215 share are here too (resultOf, browserOfSnapshot; browserOf is terminal_test.go's
// in Go).

namespace Gasho.Hub.Tests.Relay;

using Gasho.Hub.Plugins;
using Gasho.Hub.Relay;

public sealed class HeadingsTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static Dictionary<string, object?> o(object? v) => (Dictionary<string, object?>)v!;

    static string asJSON(object? v) => peer.asJSON(v);

    /// <summary>The result of the server.result with this requestId.</summary>
    internal static async Task<Dictionary<string, object?>> resultOf(peer p, string requestID)
    {
        var r = await p.next("server.result");
        Assert.True((string?)r.GetValueOrDefault("requestId") == requestID, $"server.result: {asJSON(r)}");
        return o(r["result"]);
    }

    /// <summary>Another browser's page, with the cookie of a registered one.</summary>
    internal static async Task<peer> browserOf(hubT h, string cookie)
    {
        var b = await h.dial("/ws/client", cookie);
        await b.next("snapshot");
        return b;
    }

    /// <summary>The snapshot another page of a registered browser gets.</summary>
    internal static async Task<Dictionary<string, object?>> browserOfSnapshot(hubT h, string cookie)
    {
        var p = await h.dial("/ws/client", cookie);
        return await p.next("snapshot");
    }

    /// <summary>ServerInfo.headings of a snapshot or a server message.</summary>
    static List<object?> headingsOf(Dictionary<string, object?> msg)
    {
        var list = o(msg["server"]).GetValueOrDefault("headings") as List<object?>;
        Assert.True(list is not null, $"no headings: {asJSON(msg["server"])}");
        return list;
    }

    /// <summary>MachineInfo.worktreeHeadings of a machine message (null when it has none).</summary>
    static Dictionary<string, object?>? placedOf(Dictionary<string, object?> msg) =>
        o(msg["machine"]).GetValueOrDefault("worktreeHeadings") as Dictionary<string, object?>;

    /// <summary>The working server machine of a snapshot.</summary>
    static Dictionary<string, object?> machineIn(Dictionary<string, object?> snapshot, string machine)
    {
        foreach (var x in (List<object?>)snapshot["machines"]!)
        {
            if ((string?)o(x)["id"] == machine)
            {
                return m(("machine", x));
            }
        }
        Assert.Fail($"no machine {machine}: {asJSON(snapshot["machines"])}");
        return null!;
    }

    static Dictionary<string, object?> heading(string id, string title) => m(("id", id), ("title", title));

    // The headings of 「手で決めた状態」 and the heading each worktree was put in are the Gasho server's: told to every
    // browser when one changes them, and kept over a restart (4rtofl/Gasho.Hub#99).
    [Fact]
    public async Task TestTheHeadingsOfTheWorktreesAreToldToEveryBrowserAndKept()
    {
        await using var h = await hubT.start();
        var (machine, _, pc, cookie) = await h.registered("1.24.0");
        var phone = await browserOf(h, cookie);
        var defaults = l(heading("in-progress", "進行中"), heading("in-review", "レビュー待ち"));
        async Task<Dictionary<string, object?>> connect()
        {
            var p = await h.dial("/ws/client", cookie);
            return await p.next("snapshot");
        }
        var got = headingsOf(await connect());
        Assert.True(asJSON(got) == asJSON(defaults), $"at first: {asJSON(got)}");

        // A heading added comes last, with an id of its own.
        await pc.send(m(("type", "heading.add"), ("requestId", "a"), ("title", "  完了  ")));
        string added = "";
        foreach (var p in new[] { pc, phone })
        {
            got = headingsOf(await p.next("server"));
            Assert.True(got.Count == 3 && (string?)o(got[2])["title"] == "完了", $"added: {asJSON(got)}");
            added = (string)o(got[2])["id"]!;
        }
        var r = await resultOf(pc, "a");
        Assert.True(Equals(r["ok"], true) && (string?)r.GetValueOrDefault("headingId") == added, $"add: {asJSON(r)} ({added})");

        // Renamed, the heading keeps its id; moved up, it changes places with the one before it.
        await pc.send(m(("type", "heading.rename"), ("requestId", "b"), ("id", "in-review"), ("title", "レビュー中")));
        await pc.send(m(("type", "heading.move"), ("requestId", "c"), ("id", added), ("delta", -1)));
        var want = l(heading("in-progress", "進行中"), heading(added, "完了"), heading("in-review", "レビュー中"));
        await phone.next("server");
        got = headingsOf(await phone.next("server"));
        Assert.True(asJSON(got) == asJSON(want), $"renamed and moved: {asJSON(got)}");
        // Moved past the end, nothing changes.
        await pc.send(m(("type", "heading.move"), ("requestId", "d"), ("id", "in-progress"), ("delta", -1)));
        foreach (string rid in (string[])["b", "c", "d"])
        {
            r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], true), $"{rid}: {asJSON(r)}");
        }

        // A worktree put in a heading is told with its working server, to every browser.
        await pc.send(m(("type", "worktree.place"), ("requestId", "e"), ("machine", machine), ("path", "/w/a"), ("heading", added)));
        await pc.send(m(("type", "worktree.place"), ("requestId", "f"), ("machine", machine), ("path", "/w/b"), ("heading", "in-progress")));
        await phone.next("machine");
        var placed = placedOf(await phone.next("machine"));
        Assert.True(asJSON(placed) == asJSON(m(("/w/a", added), ("/w/b", "in-progress"))), $"placed: {asJSON(placed)}");
        foreach (string rid in (string[])["e", "f"])
        {
            r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], true), $"{rid}: {asJSON(r)}");
        }

        // What cannot be done changes nothing, and says why.
        foreach (var (rid, msg) in new (string, Dictionary<string, object?>)[]
        {
            ("g", m(("type", "heading.add"), ("title", " "))),
            ("h", m(("type", "heading.add"), ("title", "改\n行"))),
            ("i", m(("type", "heading.rename"), ("id", "none"), ("title", "x"))),
            ("j", m(("type", "heading.move"), ("id", added), ("delta", 2))),
            ("k", m(("type", "heading.remove"), ("id", "none"))),
            ("l", m(("type", "worktree.place"), ("machine", machine), ("path", "/w/a"), ("heading", "none"))),
            ("m", m(("type", "worktree.place"), ("machine", "none"), ("path", "/w/a"), ("heading", added))),
            ("n", m(("type", "worktree.place"), ("machine", machine), ("path", "w/a"), ("heading", added))),
        })
        {
            msg["requestId"] = rid;
            await pc.send(msg);
            r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], false) && r.GetValueOrDefault("error") is string { Length: > 0 }, $"{rid}: {asJSON(r)}");
        }

        await h.restart();
        var snapshot = await connect();
        got = headingsOf(snapshot);
        Assert.True(asJSON(got) == asJSON(want), $"headings after a restart: {asJSON(got)}");
        placed = placedOf(machineIn(snapshot, machine));
        Assert.True(asJSON(placed) == asJSON(m(("/w/a", added), ("/w/b", "in-progress"))), $"placed after a restart: {asJSON(placed)}");
    }

    // Removing a heading takes the worktrees put in it out: they are told in no heading (「その他」). Taking a worktree
    // out (no heading) does the same for it alone.
    [Fact]
    public async Task TestAWorktreeOfAHeadingRemovedIsInNone()
    {
        await using var h = await hubT.start();
        var (machine, _, pc, cookie) = await h.registered("1.24.0");
        var phone = await browserOf(h, cookie);
        string[] paths = ["/w/a", "/w/b", "/w/c"];
        for (int i = 0; i < paths.Length; i++)
        {
            string into = i == 2 ? "in-review" : "in-progress";
            await pc.send(m(("type", "worktree.place"), ("requestId", paths[i]), ("machine", machine), ("path", paths[i]), ("heading", into)));
            await phone.next("machine");
        }
        await pc.send(m(("type", "worktree.place"), ("requestId", "out"), ("machine", machine), ("path", "/w/b"), ("heading", null)));
        var placed = placedOf(await phone.next("machine"));
        Assert.True(asJSON(placed) == asJSON(m(("/w/a", "in-progress"), ("/w/c", "in-review"))), $"taken out: {asJSON(placed)}");

        await pc.send(m(("type", "heading.remove"), ("requestId", "r"), ("id", "in-progress")));
        var got = headingsOf(await phone.next("server"));
        Assert.True(asJSON(got) == asJSON(l(heading("in-review", "レビュー待ち"))), $"removed: {asJSON(got)}");
        placed = placedOf(await phone.next("machine"));
        Assert.True(asJSON(placed) == asJSON(m(("/w/c", "in-review"))), $"its worktrees: {asJSON(placed)}");
        await pc.send(m(("type", "heading.remove"), ("requestId", "s"), ("id", "in-review")));
        await phone.next("server");
        placed = placedOf(await phone.next("machine"));
        Assert.True(placed is null, $"none put in any: {asJSON(placed)}");

        // None is kept as none, not taken for never changed.
        await h.restart();
        var p = await h.dial("/ws/client", cookie);
        got = headingsOf(await p.next("snapshot"));
        Assert.True(got.Count == 0, $"after a restart: {asJSON(got)}");
    }

    // Every worktree keeps its heading, however many there are: none is forgotten for being old (the plugin forgot
    // those past 300).
    [Fact]
    public async Task TestNoWorktreeIsForgottenPast300()
    {
        await using var h = await hubT.start();
        var (machine, _, pc, cookie) = await h.registered("1.24.0");
        const int n = 320;
        for (int i = 0; i < n; i++)
        {
            string rid = i.ToString(System.Globalization.CultureInfo.InvariantCulture);
            await pc.send(m(("type", "worktree.place"), ("requestId", rid), ("machine", machine), ("path", $"/w/{i:000}"), ("heading", "in-progress")));
            var r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], true), $"{i}: {asJSON(r)}");
        }
        await h.restart();
        var p = await h.dial("/ws/client", cookie);
        var got = placedOf(machineIn(await p.next("snapshot"), machine));
        Assert.True(got?.Count == n && (string?)got["/w/000"] == "in-progress", $"{got?.Count} placed");
    }

    /// <summary>The relay started with the plugin Worktree Status installed, as its 1.0.0 is (web part only). Its folder
    /// is dir's.</summary>
    static async Task<hubT> withWorktreeStatus(T dir)
    {
        string root = dir.TempDir();
        string folder = Path.Combine(root, "plugins", "worktree-status");
        Directory.CreateDirectory(folder);
        const string manifest = """{"id":"worktree-status","name":"Worktree Status","version":"1.0.0","api":"1.9","web":{"js":"web.js"}}""";
        foreach (var (name, data) in new Dictionary<string, string> { ["gasho-plugin.json"] = manifest, ["web.js"] = "export default {}" })
        {
            File.WriteAllText(Path.Combine(folder, name), data);
        }
        var registry = plugins.NewRegistry(Path.Combine(root, "plugins"), Path.Combine(root, "cache"));
        registry.Scan();
        var e = registry.Get("worktree-status");
        Assert.True(e is { Revision: not null }, $"plugin: {e}");
        return await hubT.start(new relay.Sources { Plugins = registry });
    }

    // A screen that still runs the plugin Worktree Status (not updated yet) keeps its shared values as before, and what
    // it writes is moved to the headings, until a browser changes them there: from then on, the plugin's values are its
    // own.
    [Fact]
    public async Task TestWhatThePluginWritesIsMovedUntilTheHeadingsAreChanged()
    {
        using var dir = new T();
        await using var h = await withWorktreeStatus(dir);
        var (machine, _, pc, cookie) = await h.registered("1.24.0");
        var phone = await browserOf(h, cookie);
        async Task shared(string rid, string key, object? value)
        {
            await pc.send(m(("type", "plugin.shared"), ("requestId", rid), ("plugin", "worktree-status"), ("key", key), ("value", value)));
            var r = await pc.next("plugin.result");
            Assert.True((string?)r["requestId"] == rid && Equals(o(r["result"])["ok"], true), $"plugin.shared: {asJSON(r)}");
        }
        string key = machine + "\u001f/w/a";
        await shared("a", "headings", l(heading("in-progress", "進行中"), heading("h-x", "完了")));
        var got = headingsOf(await phone.next("server"));
        Assert.True(asJSON(got) == asJSON(l(heading("in-progress", "進行中"), heading("h-x", "完了"))), $"headings moved: {asJSON(got)}");
        await shared("b", "placed", m((key, "h-x")));
        var placed = placedOf(await phone.next("machine"));
        Assert.True(asJSON(placed) == asJSON(m(("/w/a", "h-x"))), $"placed moved: {asJSON(placed)}");
        // The plugin reads its own values back, as before.
        var p = await h.dial("/ws/client", cookie);
        foreach (var info in (List<object?>)(await p.next("snapshot"))["plugins"]!)
        {
            object? values = o(info).GetValueOrDefault("shared");
            var want = m(("headings", l(heading("in-progress", "進行中"), heading("h-x", "完了"))), ("placed", m((key, "h-x"))));
            Assert.True(asJSON(values) == asJSON(want), $"the plugin's values: {asJSON(values)}");
        }

        await pc.send(m(("type", "heading.rename"), ("requestId", "c"), ("id", "h-x"), ("title", "済み")));
        await phone.next("server");
        await shared("d", "placed", m());
        await shared("e", "headings", l());
        await phone.notSent("server");
        var snapshot = await browserOfSnapshot(h, cookie);
        got = headingsOf(snapshot);
        Assert.True(asJSON(got) == asJSON(l(heading("in-progress", "進行中"), heading("h-x", "済み"))), $"headings, once changed here: {asJSON(got)}");
        placed = placedOf(machineIn(snapshot, machine));
        Assert.True(asJSON(placed) == asJSON(m(("/w/a", "h-x"))), $"placed, once changed here: {asJSON(placed)}");
    }
}
