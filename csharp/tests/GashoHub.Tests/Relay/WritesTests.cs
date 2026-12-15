// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/relay/writes_test.go.

namespace Gasho.Hub.Tests.Relay;

using static Gasho.Hub.Relay.relay;

public sealed class WritesTests
{
    // Failing writes are logged at once, then a line a minute at most; their working again is logged only after a line
    // said they failed. Browsers are told as the failures begin, with each line, and as they end.
    [Fact]
    public void TestFailingWritesAreLoggedOnceAMinuteAtMost()
    {
        var full = new Exception("database or disk is full");
        var w = new dbWrites();
        int i = 0;
        foreach (var (at, line, tell) in new (long At, string Line, bool Tell)[]
        {
            (1_000, "hub.db: cannot write events: database or disk is full", true),
            (2_000, "", false),
            (61_000, "hub.db: cannot write events: database or disk is full (2 writes failed since the last line)", true),
            (0, "hub.db: writes work again", true),
            // Again within the minute: not logged, and so neither is its end.
            (62_000, "", true),
            (0, "", true),
            (0, "", false),
        })
        {
            var got = at != 0 ? w.failed(at, "events", full) : w.worked("events");
            Assert.True(got == (line, tell), $"{i}: {got}");
            i++;
        }
        Assert.Null(w.info());
    }

    // A write that works ends only the failures of its own table: on a full disk an UPDATE in place can work while an
    // INSERT fails, and the failures shown are not to come and go with it. They end, and browsers are told so, once each
    // table that failed is written again; since is when the writes still failing began.
    [Fact]
    public void TestAWriteThatWorksEndsOnlyTheFailuresOfItsTable()
    {
        var full = new Exception("database or disk is full");
        var w = new dbWrites();
        var (line, tell) = w.failed(1_000, "events", full);
        Assert.True(line != "" && tell, $"events: {line} {tell}");
        // Another table that works, and one that begins to fail.
        Assert.Equal(("", false), w.worked("devices"));
        Assert.Equal(("", true), w.failed(2_000, "notifications", new Exception("disk I/O error")));
        Assert.Equal(new Dictionary<string, object?> { ["since"] = 1_000L, ["at"] = 2_000L, ["error"] = "disk I/O error" }, w.info());
        // The events are written again: the notifications still fail, since they began.
        Assert.Equal(("", false), w.worked("events"));
        Assert.Equal(new Dictionary<string, object?> { ["since"] = 2_000L, ["at"] = 2_000L, ["error"] = "disk I/O error" }, w.info());
        Assert.Equal(("", false), w.failed(3_000, "notifications", full));
        Assert.Equal(new Dictionary<string, object?> { ["since"] = 2_000L, ["at"] = 3_000L, ["error"] = "database or disk is full" }, w.info());
        Assert.Equal(("hub.db: writes work again (2 more failed before)", true), w.worked("notifications"));
        Assert.Null(w.info());
    }
}
