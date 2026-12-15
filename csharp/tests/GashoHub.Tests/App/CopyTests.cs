// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/app/copy_test.go.

namespace Gasho.Hub.Tests.App;

using Gasho.Hub.App;
using Gasho.Hub.Db;
using Microsoft.Data.Sqlite;

public sealed class CopyTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    /// <summary>The files of dir with their contents and times of change.</summary>
    static Dictionary<string, string> seen(string dir)
    {
        var got = new Dictionary<string, string>(StringComparer.Ordinal);
        foreach (var file in Directory.GetFiles(dir))
        {
            string time = File.GetLastWriteTimeUtc(file).ToString("O", System.Globalization.CultureInfo.InvariantCulture);
            got[Path.GetFileName(file)] = time + " " + Convert.ToBase64String(File.ReadAllBytes(file));
        }
        return got;
    }

    static List<string> names(Dictionary<string, string> m) => [.. m.Keys.Order(StringComparer.Ordinal)];

    static void copied(string file, string to)
    {
        using (var ro = app.ReadOnly(file))
        {
            app.CopyFrom(ro, to, TestContext.Current.CancellationToken);
        }
        using var c = app.New(to);
        string v = db.SelectOne<string>(c.DB, "SELECT value FROM meta WHERE key = 'k'");
        Assert.Equal("v", v);
    }

    /// <summary>Whether the files keep their contents and times of change.</summary>
    static void same(Dictionary<string, string> before, Dictionary<string, string> after, params string[] files)
    {
        foreach (var f in files)
        {
            Assert.True(before.TryGetValue(f, out var b) && after.GetValueOrDefault(f) == b, $"{f} changed");
        }
    }

    [Fact]
    public void TestTheDatabaseIsCopiedReadOnlyAndLeftAsItWas()
    {
        string dir = Path.Combine(t.TempDir(), "hub");
        Directory.CreateDirectory(dir);
        string file = Path.Combine(dir, "hub.db");
        var a = app.New(file);
        string output = t.TempDir();
        try
        {
            app.Migrate(a);
            db.Exec(a.DB, "INSERT INTO meta (key, value) VALUES ('k', 'v')");

            // Kept open, as the running Gasho server keeps it: hub.db and its -wal stay as they are, nothing is
            // checkpointed. (-shm is shared memory: any reader of a WAL database, read only or not, marks there what it
            // reads.)
            var before = seen(dir);
            Assert.Equal((string[])["hub.db", "hub.db-shm", "hub.db-wal"], names(before));
            Thread.Sleep(20);
            copied(file, Path.Combine(output, "it's a copy.db"));
            var after = seen(dir);
            same(before, after, "hub.db", "hub.db-wal");
            Assert.Equal(names(before), names(after));
        }
        finally
        {
            // Closed (checkpointed, no -wal or -shm): hub.db stays as it is.
            a.Dispose();
        }

        // A read-only connection to a WAL database makes an empty -wal and a -shm to read through, and may not take them
        // away: the next one to open it uses them.
        {
            var before = seen(dir);
            Assert.Equal((string[])["hub.db"], names(before));
            Thread.Sleep(20);
            copied(file, Path.Combine(output, "closed.db"));
            var after = seen(dir);
            same(before, after, "hub.db");
            var wal = new FileInfo(file + "-wal");
            Assert.True(!wal.Exists || wal.Length == 0, $"-wal of {(wal.Exists ? wal.Length : 0)} bytes");
        }

        // It writes nothing: neither into the database, nor a database that is not there.
        using (var ro = app.ReadOnly(file))
        {
            ro.Open();
            using var cmd = ro.CreateCommand();
            cmd.CommandText = "INSERT INTO meta (key, value) VALUES ('x', 'y')";
            Assert.Throws<SqliteException>(() => cmd.ExecuteNonQuery());
        }
        using (var none = app.ReadOnly(Path.Combine(dir, "none.db")))
        {
            Assert.Throws<GoError>(() => app.CopyFrom(none, Path.Combine(output, "none-copy.db"), TestContext.Current.CancellationToken));
        }
        Assert.False(File.Exists(Path.Combine(dir, "none.db")), "made the database it copies");
    }
}
