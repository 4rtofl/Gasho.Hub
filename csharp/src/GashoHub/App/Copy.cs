// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The copies of hub.db an update keeps and checks: go/internal/app/copy.go.

namespace Gasho.Hub.App;

using Gasho.Hub.Db;
using Microsoft.Data.Sqlite;
using SQLitePCL;

public static partial class app
{
    /// <summary>Copies the database ctx (an application's) into the file to with SQLite's VACUUM INTO: a consistent
    /// copy while the Gasho server keeps the database open (db::copy_to of the Rust gasho-hub). An update keeps it as
    /// hub.db.before-&lt;version&gt;, and checks a new version on another.</summary>
    public static void CopyDB(db.DB ctx, string to) => db.Exec(ctx, vacuumInto(to));

    static string vacuumInto(string to) => "VACUUM INTO '" + to.Replace("'", "''", StringComparison.Ordinal) + "'";

    /// <summary>Opens the database dbFile read only (mode=ro), only to copy it (CopyFrom), never migrated:
    /// `gasho-hub install` and `service use` copy the database of the Gasho server running now, which keeps it and may
    /// be writing it (configure_read_only of the Rust gasho-hub). Read only, it writes nothing into hub.db or its -wal
    /// and checkpoints nothing; as any reader of a WAL database, it marks in -shm what it reads, and makes an empty -wal
    /// and a -shm when they are not there. As the Go gasho-hub opens it through database/sql rather than Laravel Go's db
    /// package (which sets journal_mode(wal), a write), it is a connection of Microsoft.Data.Sqlite rather than a db.DB:
    /// it opens the file at its first query, as sql.Open does, and is closed by Dispose.</summary>
    public static SqliteConnection ReadOnly(string dbFile)
    {
        string file = filepath.Abs(dbFile);
        db.DB.Init();
        var builder = new SqliteConnectionStringBuilder
        {
            DataSource = file,
            Mode = SqliteOpenMode.ReadOnly,
            Pooling = false,
            // _pragma=busy_timeout(5000).
            DefaultTimeout = (int)db.DB.BusyTimeout.TotalSeconds,
        };
        return new SqliteConnection(builder.ToString());
    }

    /// <summary>Copies the database opened by ReadOnly into the file to with VACUUM INTO, which a read-only connection
    /// may run.</summary>
    public static void CopyFrom(SqliteConnection from, string to, CancellationToken ct)
    {
        ct.ThrowIfCancellationRequested();
        string sql = vacuumInto(to);
        try
        {
            if (from.State != System.Data.ConnectionState.Open)
            {
                from.Open();
                using var timeout = from.CreateCommand();
                timeout.CommandText = "PRAGMA busy_timeout = 5000";
                timeout.ExecuteNonQuery();
            }
            using var cmd = from.CreateCommand();
            cmd.CommandText = sql;
            cmd.ExecuteNonQuery();
        }
        catch (SqliteException e)
        {
            throw sqliteError(from, e);
        }
    }

    /// <summary>A failed query of a connection of its own, as modernc's SQLite writes it ("&lt;errstr&gt;:
    /// &lt;errmsg&gt; (&lt;code&gt;)").</summary>
    static GoError sqliteError(SqliteConnection c, SqliteException e)
    {
        int code = e.SqliteExtendedErrorCode;
        string errstr = raw.sqlite3_errstr(e.SqliteErrorCode).utf8_to_string() ?? "";
        string errmsg = c.Handle is { } h ? raw.sqlite3_errmsg(h).utf8_to_string() ?? "" : "";
        string message = errmsg == "" || errmsg == errstr ? $"{errstr} ({code})" : $"{errstr}: {errmsg} ({code})";
        return new GoError(message, e);
    }
}
