// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/store/relay_test.go.

namespace Gasho.Hub.Tests.Store;

using Gasho.Hub.Db;
using Gasho.Hub.HubDb;
using Gasho.Hub.Migrations;
using Gasho.Hub.Store;

public sealed class StoreTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    // The records of operations are read through the index events_event, not by reading every event (hook events are
    // most of them): a query that names the event otherwise, json_extract(data, ...) as before, would not use it.
    [Fact]
    public void TestTheRecordsOfOperationsAreReadThroughTheirIndex()
    {
        using var d = db.Open(Path.Combine(t.TempDir(), "hub.db"));
        hubdb.Migrate(d, migrations.All);
        foreach (var (q, want) in new Dictionary<string, string>
        {
            [store.operationsSince] = "USING INDEX events_event (event>? AND event<?)",
            [store.latestOperations] = "USING INDEX events_event (event>? AND event<?)",
            // In the order of the index: no sorting.
            [store.sentSince] = "USING INDEX events_event (event=? AND at>?)",
        })
        {
            var plan = db.Select(d, "EXPLAIN QUERY PLAN " + q, r => r.Str("detail"), 0L, 0L);
            string got = string.Join("; ", plan);
            Assert.True(got.Contains(want, StringComparison.Ordinal) && !(q == store.sentSince && got.Contains("TEMP B-TREE", StringComparison.Ordinal)), $"{q}: {got}");
        }
    }
}
