// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/channel/channel_test.go.

namespace Gasho.Hub.Tests.Channel;

using Gasho.Hub.App;
using Gasho.Hub.Channel;
using Gasho.Hub.Db;
using Gasho.Hub.Store;

public sealed class ChannelTests : IDisposable
{
    readonly T t = new();
    app.App? a;

    public void Dispose()
    {
        a?.Dispose();
        t.Dispose();
    }

    (db.DB, string) open()
    {
        string dbFile = filepath.Join(t.TempDir(), "data", "hub.db");
        a = app.New(dbFile);
        app.Migrate(a);
        return (a.DB, dbFile);
    }

    [Fact]
    public void TestBetaUntilSetAndKeptInMeta()
    {
        var (ctx, _) = open();
        Assert.Equal(channel.Beta, channel.Get(ctx));
        channel.Set(ctx, channel.Stable);
        Assert.Equal(channel.Stable, channel.Get(ctx));
        Assert.Equal("stable", store.GetMeta(ctx, "release_channel"));
        Assert.Throws<GoError>(() => channel.Set(ctx, new channel.Channel("nightly")));
        // A value it does not know (written by a later version, say): the default.
        store.SetMeta(ctx, channel.MetaKey, "nightly");
        Assert.Equal(channel.Beta, channel.Get(ctx));
    }

    [Fact]
    public void TestTheChannelLeftByTheInstallerIsTakenInOnce()
    {
        var (ctx, dbFile) = open();
        Assert.Null(channel.TakePending(ctx, dbFile));
        channel.SetPending(dbFile, channel.Stable);
        Assert.Equal(filepath.Join(filepath.Dir(dbFile), "hub-release-channel"), channel.PendingFile(dbFile));
        Assert.Equal(channel.Stable, channel.TakePending(ctx, dbFile));
        Assert.Equal(channel.Stable, channel.Get(ctx));
        Assert.False(File.Exists(channel.PendingFile(dbFile)), "file left");
        // Set from the screen afterwards: not taken back by a file that is gone.
        channel.Set(ctx, channel.Beta);
        Assert.Null(channel.TakePending(ctx, dbFile));
        // A file naming no channel is removed, and changes nothing.
        File.WriteAllText(channel.PendingFile(dbFile), "nightly\n");
        Assert.Null(channel.TakePending(ctx, dbFile));
        Assert.Equal(channel.Beta, channel.Get(ctx));
        Assert.False(File.Exists(channel.PendingFile(dbFile)), "bad file left");
        Assert.Throws<GoError>(() => channel.SetPending(dbFile, new channel.Channel("nightly")));
    }
}
