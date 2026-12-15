// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/sidebaritems/sidebaritems_test.go.

namespace Gasho.Hub.Tests.SidebarItems;

using Gasho.Hub.Db;
using Gasho.Hub.HubDb;
using Gasho.Hub.Json;
using Gasho.Hub.Migrations;
using Gasho.Hub.SidebarItems;

public sealed class SidebarItemsTests : IDisposable
{
    readonly T t = new();
    db.DB? d;

    public void Dispose()
    {
        d?.Dispose();
        t.Dispose();
    }

    db.DB open()
    {
        d = db.Open(filepath.Join(t.TempDir(), "hub.db"));
        hubdb.Migrate(d, migrations.All);
        return d;
    }

    static string show(sidebaritems.Items? items) => items is { } i ? json.StringifyString(i) : "none";

    static bool same(sidebaritems.Items? got, sidebaritems.Items want) =>
        got is { } g && g.Order.SequenceEqual(want.Order) && g.Hidden.SequenceEqual(want.Hidden);

    // Nothing is kept until the arrangement is set; it is kept in its order, each list apart, and both lists empty go
    // back to nothing kept (4rtofl/Gasho.Hub#198).
    [Fact]
    public void TestTheArrangementIsKeptInItsOrder()
    {
        var ctx = open();
        Assert.True(sidebaritems.Get(ctx) is null, $"at first: {show(sidebaritems.Get(ctx))}");
        var want = new sidebaritems.Items { Order = ["plugins", "home", "plugin:p:x"], Hidden = ["plugin:p:x", "plugin:a:b"] };
        sidebaritems.Set(ctx, want);
        Assert.True(same(sidebaritems.Get(ctx), want), $"set: {show(sidebaritems.Get(ctx))}");
        var hiddenOnly = new sidebaritems.Items { Order = [], Hidden = ["plugin:a:b"] };
        sidebaritems.Set(ctx, hiddenOnly);
        Assert.True(same(sidebaritems.Get(ctx), hiddenOnly), $"hidden only: {show(sidebaritems.Get(ctx))}");
        sidebaritems.Set(ctx, new sidebaritems.Items());
        Assert.True(sidebaritems.Get(ctx) is null, $"back to the default: {show(sidebaritems.Get(ctx))}");
        Assert.Equal("""{"order":[],"hidden":["plugin:a:b"]}""", json.StringifyString(hiddenOnly));
    }
}
