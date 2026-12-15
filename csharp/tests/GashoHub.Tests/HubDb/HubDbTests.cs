// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/hubdb/hubdb_test.go: Gasho.Hub#4, "hub.db の版を守るテスト（CI）". The migrations of this gasho-hub must
// keep the two rules of "版の決まり" (HubDb.cs), so that an earlier gasho-hub still opens hub.db after it.
//
//  1. An empty database gets the tables of schema 7, and user_version SchemaVersion (7 or above).
//  2. A hub.db as the TypeScript gasho-hub left it (the tables of tests/schema/0.28.1.json, with a row in each) keeps
//     its rows, and its user_version does not go down.
//  3. Migrating again changes nothing.
//  4. Run one at a time, no migration leaves user_version below 7 or lowers it.
//  5. Against the schema of each earlier release (tests/schema/<version>.json), a table or column that is gone or
//     changed needs min_schema raised above that release's schema.
//  6. A database whose min_schema is above SchemaVersion is refused, and left as it was.

namespace Gasho.Hub.Tests.HubDb;

using Gasho.Hub.App;
using Gasho.Hub.Db;
using Gasho.Hub.HubDb;
using Gasho.Hub.Json;
using Gasho.Hub.Migrations;
using static Gasho.Hub.Db.db;

public sealed class HubDbTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    record struct column(string Name, string Type, bool NotNull, long PK);

    /// <summary>The columns of each table, in order.</summary>
    sealed class schema : SortedDictionary<string, List<column>>
    {
        public schema()
            : base(StringComparer.Ordinal)
        {
        }

        public bool Same(schema other) =>
            Count == other.Count && this.All(kv => other.TryGetValue(kv.Key, out var c) && c.SequenceEqual(kv.Value));

        public override string ToString() => string.Join("; ", this.Select(kv => kv.Key + ": " + string.Join(", ", kv.Value)));
    }

    /// <summary>Runs work on the database file, inside an application on it.</summary>
    static TResult on<TResult>(string file, Func<DB, TResult> work)
    {
        using var a = app.New(file);
        return work(a.DB);
    }

    /// <summary>A hub.db as the TypeScript gasho-hub left it: the tables of its 0.28.1 (tests/schema/0.28.1.json), with
    /// a row in each, user_version 7, and no migrations table.</summary>
    string old(string dir)
    {
        string file = Path.Combine(dir, "old.db");
        var (_, ts) = releaseSchema(Path.Combine(T.Root(), "tests/schema/0.28.1.json"));
        on(file, ctx =>
        {
            foreach (var (table, columns) in ts)
            {
                var defs = new List<string>();
                var values = new List<string>();
                var pk = new SortedDictionary<long, string>();
                foreach (var c in columns)
                {
                    string def = $"\"{c.Name}\" {c.Type}";
                    if (c.NotNull)
                    {
                        def += " NOT NULL";
                    }
                    defs.Add(def);
                    if (c.PK > 0)
                    {
                        pk[c.PK] = $"\"{c.Name}\"";
                    }
                    values.Add(c.Type == "INTEGER" ? "1" : "'1'");
                }
                if (pk.Count > 0)
                {
                    defs.Add("PRIMARY KEY (" + string.Join(", ", pk.Values) + ")");
                }
                Unprepared(ctx, $"CREATE TABLE \"{table}\" ({string.Join(", ", defs)})");
                Unprepared(ctx, $"INSERT INTO \"{table}\" VALUES ({string.Join(", ", values)})");
            }
            Unprepared(ctx, "PRAGMA user_version = 7");
            return 0;
        });
        return file;
    }

    static List<string> tables(DB ctx) =>
        Select<string>(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'migrations' ORDER BY name");

    static schema schemaOf(DB ctx)
    {
        var output = new schema();
        foreach (var table in tables(ctx))
        {
            output[table] = Select(ctx, "SELECT name, type, \"notnull\", pk FROM pragma_table_info(?) ORDER BY cid",
                r => new column(r.Str("name"), r.Str("type"), r.Long("notnull") == 1, r.Long("pk")), table);
        }
        return output;
    }

    static SortedDictionary<string, long> counts(DB ctx)
    {
        var output = new SortedDictionary<string, long>(StringComparer.Ordinal);
        foreach (var table in tables(ctx))
        {
            output[table] = SelectOne<long>(ctx, $"SELECT count(*) FROM \"{table}\"");
        }
        return output;
    }

    static long minSchema(DB ctx)
    {
        var values = Select<string>(ctx, "SELECT value FROM meta WHERE key = 'min_schema'");
        return values.Count == 0 ? 0 : strconv.ParseInt(values[0]) ?? 0;
    }

    /// <summary>The schema of an earlier release, from tests/schema/&lt;version&gt;.json.</summary>
    static (long Schema, schema Tables) releaseSchema(string file)
    {
        var v = (Dictionary<string, object?>)json.Unmarshal(File.ReadAllBytes(file))!;
        var output = new schema();
        foreach (var (table, columns) in (Dictionary<string, object?>)v["tables"]!)
        {
            output[table] = [.. ((List<object?>)columns!).Cast<Dictionary<string, object?>>().Select(c =>
                new column((string)c["name"]!, (string)c["type"]!, (bool)c["notnull"]!, (long)(double)c["pk"]!))];
        }
        return ((long)(double)v["schema"]!, output);
    }

    static int migrate(DB ctx) => hubdb.Migrate(ctx, migrations.All);

    [Fact]
    public void TestAnEmptyDatabaseGetsTheTablesOfSchema7()
    {
        string file = Path.Combine(t.TempDir(), "empty.db");
        var (version, s) = on(file, ctx =>
        {
            migrate(ctx);
            return (hubdb.UserVersion(ctx), schemaOf(ctx));
        });
        Assert.True(hubdb.SchemaVersion >= 7, $"SchemaVersion {hubdb.SchemaVersion} is below 7");
        Assert.Equal(hubdb.SchemaVersion, version);
        var (_, ts) = releaseSchema(Path.Combine(T.Root(), "tests/schema/0.28.1.json"));
        foreach (var (table, columns) in ts)
        {
            Assert.True(s.TryGetValue(table, out var got) && got.SequenceEqual(columns),
                $"table {table} as the TypeScript gasho-hub 0.28.1 makes it: got {string.Join(", ", got ?? [])}, want {string.Join(", ", columns)}");
        }
    }

    [Fact]
    public void TestAHubDBOfTheTypeScriptGashoHubKeepsItsRowsAndItsVersion()
    {
        string file = old(t.TempDir());
        // A record of an operation, whose event the column event of events (schema 8) reads for its index.
        on(file, ctx => Exec(ctx, "INSERT INTO events (at, data) VALUES (2, '{\"event\":\"Gasho:session.input\",\"at\":2}')"));
        (long Version, SortedDictionary<string, long> Counts) read(DB ctx) => (hubdb.UserVersion(ctx), counts(ctx));
        var before = on(file, read);
        int ran = 0;
        var after = on(file, ctx =>
        {
            ran = migrate(ctx);
            return read(ctx);
        });
        Assert.True(ran != 0, "the migrations did not run on it");
        Assert.True(after.Version >= before.Version, $"user_version went down from {before.Version} to {after.Version}");
        foreach (var (table, n) in before.Counts)
        {
            Assert.True(after.Counts.GetValueOrDefault(table) == n, $"rows of {table}: {n}, then {after.Counts.GetValueOrDefault(table)}");
        }
        Assert.Equal("Gasho:session.input", on(file, ctx => SelectOne<string>(ctx, "SELECT event FROM events WHERE at = 2")));
    }

    [Fact]
    public void TestMigratingAgainChangesNothing()
    {
        string file = old(t.TempDir());
        string read(DB ctx) =>
            $"{hubdb.UserVersion(ctx)}\n{schemaOf(ctx)}\n{string.Join(",", counts(ctx))}\n" +
            string.Join(",", Select(ctx, "SELECT migration, batch FROM migrations ORDER BY id", r => r.Str("migration") + ":" + r.Long("batch")));
        string first = on(file, ctx =>
        {
            migrate(ctx);
            return read(ctx);
        });
        int ran = -1;
        string second = on(file, ctx =>
        {
            ran = migrate(ctx);
            return read(ctx);
        });
        Assert.Equal(0, ran);
        Assert.Equal(first, second);
    }

    [Fact]
    public void TestNoMigrationLeavesUserVersionBelow7OrLowersIt()
    {
        var steps = migrations.All.OrderBy(m => m.Name, StringComparer.Ordinal).ToList();
        Assert.NotEmpty(steps);
        string oldFile = old(t.TempDir());
        foreach (var file in (string[])[Path.Combine(t.TempDir(), "empty.db"), oldFile])
        {
            long last = on(file, hubdb.UserVersion);
            for (int k = 1; k <= steps.Count; k++)
            {
                long version = on(file, ctx =>
                {
                    new Migrator(ctx, steps[..k]).Migrate();
                    return hubdb.UserVersion(ctx);
                });
                Assert.True(version >= 7, $"{file}: user_version {version} after {k} migrations");
                Assert.True(version >= last, $"{file}: user_version went down from {last} to {version}");
                last = version;
            }
        }
    }

    [Fact]
    public void TestATableOrColumnGoneOrChangedNeedsMinSchemaRaised()
    {
        string file = Path.Combine(t.TempDir(), "schema.db");
        var (s, min) = on(file, ctx =>
        {
            migrate(ctx);
            return (schemaOf(ctx), minSchema(ctx));
        });
        var releases = Directory.GetFiles(Path.Combine(T.Root(), "tests/schema"), "*.json").Order(StringComparer.Ordinal).ToList();
        Assert.NotEmpty(releases);
        foreach (var release in releases)
        {
            var (releaseVersion, then) = releaseSchema(release);
            var changes = new List<string>();
            foreach (var (table, columns) in then)
            {
                if (!s.TryGetValue(table, out var current))
                {
                    changes.Add("table " + table + " is gone");
                    continue;
                }
                foreach (var c in columns)
                {
                    int i = current.FindIndex(n => n.Name == c.Name);
                    if (i < 0)
                    {
                        changes.Add($"column {table}.{c.Name} is gone");
                    }
                    else if (current[i] != c)
                    {
                        changes.Add($"column {table}.{c.Name} changed: {c} -> {current[i]}");
                    }
                }
            }
            Assert.False(changes.Count > 0 && min <= releaseVersion,
                $"{release}: the release with schema {releaseVersion} would open this hub.db and not know what changed ({string.Join("; ", changes)}); write min_schema above {releaseVersion} in meta, or keep what it reads");
        }
    }

    [Fact]
    public void TestADatabaseOnlyANewerGashoHubMayOpenIsRefusedAndLeftAsItWas()
    {
        string file = old(t.TempDir());
        long newer = hubdb.SchemaVersion + 1;
        string read(DB ctx) => $"{schemaOf(ctx)}\n{string.Join(",", counts(ctx))}";
        string before = on(file, ctx =>
        {
            Exec(ctx, "INSERT OR REPLACE INTO meta (key, value) VALUES ('min_schema', ?)", strconv.Itoa(newer));
            Unprepared(ctx, $"PRAGMA user_version = {newer}");
            return read(ctx);
        });
        var refused = on(file, ctx => Record.Exception(() => migrate(ctx)));
        Assert.NotNull(refused);
        Assert.Contains($"schema {newer} 以上の新しい Gasho サーバーでしか開けません", refused.Message, StringComparison.Ordinal);
        Assert.Equal(before, on(file, read));
    }
}
