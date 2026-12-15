// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/headings/headings_test.go.

namespace Gasho.Hub.Tests.Headings;

using Gasho.Hub.Db;
using Gasho.Hub.Headings;
using Gasho.Hub.HubDb;
using Gasho.Hub.Json;
using Gasho.Hub.Migrations;

public sealed class HeadingsTests : IDisposable
{
    readonly T t = new();
    db.DB? d;

    public void Dispose()
    {
        d?.Dispose();
        t.Dispose();
    }

    /// <summary>A hub.db with the migrations before the headings run.</summary>
    db.DB open()
    {
        d = db.Open(filepath.Join(t.TempDir(), "hub.db"));
        hubdb.Migrate(d, migrations.All.Take(2).ToList());
        return d;
    }

    static (List<headings.Heading>, Dictionary<string, Dictionary<string, object?>>) migrate(db.DB ctx)
    {
        hubdb.Migrate(ctx, migrations.All);
        return (headings.List(ctx), headings.Placed(ctx));
    }

    // The headings and the worktrees put in them that the plugin Worktree Status kept are moved with the update, with
    // the headings' ids; what cannot be read is left out, and the plugin's values are left as they are
    // (4rtofl/Gasho.Hub#99).
    [Fact]
    public void TestTheUpdateMovesWhatThePluginKept()
    {
        var ctx = open();
        foreach (var (key, value) in new (string, string)[]
        {
            ("headings", """[{"id":"in-progress","title":"進行中"},{"id":"h-mf1x-ab12","title":" 完了 "},{"id":"in-progress","title":"二度目"},{"id":"","title":"id なし"},{"id":"h-2","title":""}]"""),
            ("placed", """{"m1\u001f/w/a":"h-mf1x-ab12","m1\u001f/w/b":"in-progress","m2\u001f/w/a":"in-progress","m1\u001f/w/c":"in-review","no-folder":"in-progress","m1\u001fw/d":"in-progress"}"""),
        })
        {
            db.Exec(ctx, "INSERT INTO plugin_shared (plugin, key, value) VALUES ('worktree-status', ?, ?)", key, value);
        }
        var (list, placed) = migrate(ctx);
        Assert.Equal([new("in-progress", "進行中"), new("h-mf1x-ab12", "完了")], list);
        Assert.Equal("""{"m1":{"/w/a":"h-mf1x-ab12","/w/b":"in-progress"},"m2":{"/w/a":"in-progress"}}""", json.StringifyString(placed));
        Assert.Equal(2, db.SelectOne<long>(ctx, "SELECT count(*) FROM plugin_shared WHERE plugin = 'worktree-status'"));
    }

    // Without the plugin's values, the headings are 進行中 and レビュー待ち, with the plugin's ids, and no worktree is put
    // in any.
    [Fact]
    public void TestWithoutThePluginTheHeadingsAreTheDefaults()
    {
        var (list, placed) = migrate(open());
        Assert.Equal([new("in-progress", "進行中"), new("in-review", "レビュー待ち")], list);
        Assert.True(placed.Count == 0, $"placed: {json.StringifyString(placed)}");
    }
}
