// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// go/internal/app/app_test.go.

namespace Gasho.Hub.Tests.App;

using Gasho.Hub.App;
using Gasho.Hub.Db;

[Collection(EnvCollection.Name)]
public sealed class AppTests : IDisposable
{
    readonly T t = new();

    public void Dispose() => t.Dispose();

    /// <summary>filepath.EvalSymlinks: path with each link on the way followed.</summary>
    static string evalSymlinks(string path)
    {
        string current = "/";
        foreach (var part in path.Split('/', StringSplitOptions.RemoveEmptyEntries))
        {
            current = Path.Combine(current, part);
            if (new FileInfo(current).LinkTarget is { } target)
            {
                current = evalSymlinks(Path.GetFullPath(target, Path.GetDirectoryName(current)!));
            }
        }
        return current;
    }

    // The database is the one given, whatever the shell says of Laravel Go's settings, and the application's folder is
    // the database's, not the working directory's. Laravel Go's other settings in the shell, even ones it cannot take,
    // stop nothing: gasho-hub hands it none of them.
    [Fact]
    public void TestTheDatabaseIsTheOneGiven()
    {
        // SQLite names the file by its real path: macOS's temporary folders are under a link (/var → /private/var).
        string dir = evalSymlinks(t.TempDir());
        t.Setenv("DATABASE_URL", "sqlite:" + Path.Combine(dir, "other.db"));
        t.Setenv("DB_CONNECTION", "other");
        t.Setenv("DB_WRITE_URL", "sqlite:" + Path.Combine(dir, "other-write.db"));
        t.Setenv("LOG_LEVEL", "nonsense");
        t.Setenv("APP_DEBUG", "yes-please");
        t.Setenv("APP_BASE_PATH", Path.Combine(dir, "elsewhere"));
        string file = Path.Combine(dir, "sub", "hub.db");
        using var a = app.New(file);
        // The application has no folder of its own here (no Laravel Go): its database's is made.
        Assert.True(Directory.Exists(Path.Combine(dir, "sub")));
        app.Migrate(a);
        var files = db.Select<string>(a.DB, "SELECT file FROM pragma_database_list WHERE name = 'main'");
        Assert.Equal((string[])[file], files);
        Assert.Empty(Directory.GetFileSystemEntries(dir, "other*"));
        Assert.False(Directory.Exists(Path.Combine(dir, "elsewhere")));
    }

    // Every connection of the pool writes with synchronous NORMAL (1), not SQLite's FULL (2): the relay writes on one
    // thread, which FULL's fsync at each commit would hold (4rtofl/Gasho.Epic#41). Connections held at once are distinct
    // ones, each opened with the database's settings: each query here is made while the one around it holds its own.
    [Fact]
    public void TestEveryConnectionIsSynchronousNormal()
    {
        using var a = app.New(Path.Combine(t.TempDir(), "hub.db"));
        app.Migrate(a);
        var synchronous = new List<long>();
        void held(int depth)
        {
            db.Select(a.DB, "PRAGMA synchronous", r =>
            {
                synchronous.Add(r.Long("synchronous"));
                if (depth < 2)
                {
                    held(depth + 1);
                }
                return 0;
            });
        }
        held(0);
        Assert.Equal((long[])[1, 1, 1], synchronous);
    }
}
