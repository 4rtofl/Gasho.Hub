// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/sidebaritems_test.go: the arrangement of the sidebar's items, through the relay.

namespace Gasho.Hub.Tests.Relay;

using System.Globalization;

public sealed class SidebarItemsTests
{
    static Dictionary<string, object?> m(params (string Key, object? Value)[] pairs) => peer.m(pairs);

    static List<object?> l(params object?[] items) => [.. items];

    static string asJSON(object? v) => peer.asJSON(v);

    static Task<Dictionary<string, object?>> resultOf(peer p, string requestID) => HeadingsTests.resultOf(p, requestID);

    /// <summary>ServerInfo.sidebarItems of a snapshot or a server message (null when it has none).</summary>
    static object? sidebarItemsOf(Dictionary<string, object?> msg) =>
        ((Dictionary<string, object?>)msg["server"]!).GetValueOrDefault("sidebarItems");

    static Dictionary<string, object?> sidebarItems(List<object?> order, List<object?> hidden) => m(("order", order), ("hidden", hidden));

    /// <summary>n ids of plugins' items.</summary>
    static List<object?> ids(int n)
    {
        var output = new List<object?>(n);
        for (int i = 0; i < n; i++)
        {
            output.Add(string.Create(CultureInfo.InvariantCulture, $"plugin:p:{i}"));
        }
        return output;
    }

    // The order of the sidebar's items and those hidden are the Gasho server's: absent until someone changes them, told
    // to every browser when one does, and kept over a restart; ids it does not know are kept as they are, each once
    // (4rtofl/Gasho.Hub#198).
    [Fact]
    public async Task TestTheSidebarItemsAreToldToEveryBrowserAndKept()
    {
        await using var h = await hubT.start();
        var (_, _, pc, cookie) = await h.registered("1.24.0");
        var phone = await HeadingsTests.browserOf(h, cookie);
        object? got = sidebarItemsOf(await HeadingsTests.browserOfSnapshot(h, cookie));
        Assert.True(got is null, $"at first: {asJSON(got)}");

        await pc.send(m(("type", "sidebarItems.set"), ("requestId", "a"),
            ("order", l("plugin:just-chat:chat", "home", "devices", "home", "plugin:gone:x", "beta")),
            ("hidden", l("plugin:kanban:board", "plugin:kanban:board", "plugin:gone:x"))));
        var want = sidebarItems(l("plugin:just-chat:chat", "home", "devices", "plugin:gone:x", "beta"), l("plugin:kanban:board", "plugin:gone:x"));
        foreach (var p in new[] { pc, phone })
        {
            got = sidebarItemsOf(await p.next("server"));
            Assert.True(asJSON(got) == asJSON(want), $"set: {asJSON(got)}");
        }
        var r = await resultOf(pc, "a");
        Assert.True(Equals(r["ok"], true), $"set: {asJSON(r)}");

        await h.restart();
        got = sidebarItemsOf(await HeadingsTests.browserOfSnapshot(h, cookie));
        Assert.True(asJSON(got) == asJSON(want), $"after a restart: {asJSON(got)}");
    }

    // order [] and hidden [] go back to the default: sidebarItems is no longer told, after a restart too. Only one of the
    // two empty is kept as it is.
    [Fact]
    public async Task TestEmptyListsGoBackToTheDefault()
    {
        await using var h = await hubT.start();
        var (_, _, pc, cookie) = await h.registered("1.24.0");
        async Task<object?> set(string rid, List<object?> order, List<object?> hidden)
        {
            await pc.send(m(("type", "sidebarItems.set"), ("requestId", rid), ("order", order), ("hidden", hidden)));
            object? told = sidebarItemsOf(await pc.next("server"));
            var r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], true), $"{rid}: {asJSON(r)}");
            return told;
        }
        object? got = await set("a", l(), l("plugin:p:x"));
        Assert.True(asJSON(got) == asJSON(sidebarItems(l(), l("plugin:p:x"))), $"hidden only: {asJSON(got)}");
        got = await set("b", l(), l());
        Assert.True(got is null, $"back to the default: {asJSON(got)}");
        await h.restart();
        got = sidebarItemsOf(await HeadingsTests.browserOfSnapshot(h, cookie));
        Assert.True(got is null, $"after a restart: {asJSON(got)}");
    }

    // What cannot be kept fails with why, and changes nothing: no server is told, and what was kept stays.
    [Fact]
    public async Task TestSidebarItemsThatCannotBeKeptChangeNothing()
    {
        await using var h = await hubT.start();
        var (_, _, pc, cookie) = await h.registered("1.24.0");
        var phone = await HeadingsTests.browserOf(h, cookie);
        var kept = sidebarItems(l("devices", "home"), l("plugin:p:x"));
        await pc.send(m(("type", "sidebarItems.set"), ("requestId", "kept"), ("order", l("devices", "home")), ("hidden", l("plugin:p:x"))));
        await pc.next("server");
        await phone.next("server");
        await resultOf(pc, "kept");

        string tooLong = "plugin:p:" + new string('a', 200 - "plugin:p:".Length);
        var manyRepeated = ids(200);
        manyRepeated.Add("plugin:p:0");
        foreach (var (rid, msg) in new (string, Dictionary<string, object?>)[]
        {
            ("order too many", m(("order", ids(201)), ("hidden", l()))),
            ("hidden too many", m(("order", l()), ("hidden", ids(201)))),
            ("too many, repeated", m(("order", manyRepeated), ("hidden", l()))),
            ("an empty id", m(("order", l("home", "")), ("hidden", l()))),
            ("an empty hidden", m(("order", l()), ("hidden", l("")))),
            ("an id too long", m(("order", l(tooLong + "b")), ("hidden", l()))),
            ("a hidden too long", m(("order", l()), ("hidden", l(tooLong + "b")))),
            ("not a string", m(("order", l("home", 1)), ("hidden", l()))),
            ("hidden of Gasho", m(("order", l()), ("hidden", l("devices")))),
            ("hidden 'plugin'", m(("order", l()), ("hidden", l("plugins")))),
            ("no order", m(("hidden", l()))),
            ("no hidden", m(("order", l()))),
            ("order not a list", m(("order", "home"), ("hidden", l()))),
            ("hidden null", m(("order", l()), ("hidden", null))),
        })
        {
            msg["type"] = "sidebarItems.set";
            msg["requestId"] = rid;
            await pc.send(msg);
            var r = await resultOf(pc, rid);
            Assert.True(Equals(r["ok"], false) && r.GetValueOrDefault("error") is string { Length: > 0 }, $"{rid}: {asJSON(r)}");
        }
        await phone.notSent("server");
        object? got = sidebarItemsOf(await HeadingsTests.browserOfSnapshot(h, cookie));
        Assert.True(asJSON(got) == asJSON(kept), $"kept: {asJSON(got)}");

        // At the limits, it is kept: 200 ids of 200 characters.
        var at = new List<object?>(200);
        for (int i = 0; i < 200; i++)
        {
            at.Add(string.Create(CultureInfo.InvariantCulture, $"{tooLong[..197]}{i:000}"));
        }
        await pc.send(m(("type", "sidebarItems.set"), ("requestId", "limits"), ("order", at), ("hidden", at)));
        got = sidebarItemsOf(await phone.next("server"));
        Assert.True(asJSON(got) == asJSON(sidebarItems(at, at)), $"at the limits: {asJSON(got)}");
        var limits = await resultOf(pc, "limits");
        Assert.True(Equals(limits["ok"], true), $"at the limits: {asJSON(limits)}");
    }
}
