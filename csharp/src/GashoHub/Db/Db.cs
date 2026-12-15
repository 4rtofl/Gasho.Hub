// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package db is what the Go gasho-hub has of Laravel Go's db package (go.laravel.com/db, with its SQLite driver):
// hub.db opened as it opens it, and its queries. In Go, each function of store, hubdb and the like takes a ctx that
// carries the database (or the transaction it runs in); in C#, it takes that database as db.DB ctx (hub.db, or the
// DB of a transaction that db.Transaction gives), and calls db.Select(ctx, ...), db.Exec(ctx, ...) as Go does. The calls
// are synchronous: SQLite is, under Microsoft.Data.Sqlite as under modernc.

namespace Gasho.Hub.Db;

using System.Collections.Concurrent;
using Microsoft.Data.Sqlite;
using SQLitePCL;

public static partial class db
{

    /// <summary>Opens hub.db as Laravel Go's SQLite driver opens it (DB.Open).</summary>
    public static DB Open(string file, bool synchronousNormal = true) => DB.Open(file, synchronousNormal);

    /// <summary>db.Select[T] of a scalar: the first column of each row.</summary>
    public static List<T> Select<T>(DB ctx, string query, params object?[] args) => ctx.Select<T>(query, args);

    /// <summary>db.Select[T] of a row type: each row read by map.</summary>
    public static List<T> Select<T>(DB ctx, string query, Func<Row, T> map, params object?[] args) => ctx.Select(query, map, args);

    /// <summary>db.SelectOne[T]: NotFoundError when there is no row.</summary>
    public static T SelectOne<T>(DB ctx, string query, params object?[] args) => ctx.SelectOne<T>(query, args);

    /// <summary>db.Exec: how many rows it changed (RowsAffected).</summary>
    public static long Exec(DB ctx, string query, params object?[] args) => ctx.Exec(query, args);

    /// <summary>db.Unprepared.</summary>
    public static void Unprepared(DB ctx, string query) => ctx.Unprepared(query);

    /// <summary>db.Transaction.</summary>
    public static void Transaction(DB ctx, Action<DB> fn) => ctx.Transaction(fn);

    /// <summary>db.TransactionValue.</summary>
    public static T TransactionValue<T>(DB ctx, Func<DB, T> fn) => ctx.Transaction(fn);

    /// <summary>An error of a query, as Laravel Go's db.QueryError writes it: SQLite's message, then the query.</summary>
    public class QueryError(string message, int sqliteCode, Exception? inner) : GoError(message, inner!)
    {
        /// <summary>SQLite's (extended) result code.</summary>
        public int SqliteCode { get; } = sqliteCode;

        /// <summary>The database's own error, without the query: Laravel Go's QueryError.Err.</summary>
        public string Err { get; init; } = message;
    }

    /// <summary>A query expecting a row found none: Laravel Go's db.NotFoundError.</summary>
    public class NotFoundError() : GoError("db: no row matched the query");

    /// <summary>hub.db, or a transaction on it. Safe for concurrent use, but for the DB of a transaction (as Go's *sql.Tx).
    /// </summary>
    public sealed class DB : IDisposable
    {
        /// <summary>How long a query waits for another connection's lock, as Laravel Go's busy_timeout(5000).</summary>
        public static readonly TimeSpan BusyTimeout = TimeSpan.FromSeconds(5);

        /// <summary>The connections kept open when not in use, as database/sql keeps (MaxIdleConns 2).</summary>
        const int MaxIdle = 2;

        // sqlite3_db_config: double-quoted names are never text (Laravel Go's _dqs=0).
        const int DbConfigDqsDml = 1013;
        const int DbConfigDqsDdl = 1014;

        static readonly Lock InitLock = new();
        static bool initialized;

        readonly string? connectionString;
        readonly ConcurrentBag<SqliteConnection>? idle;
        readonly bool synchronousNormal;
        bool closed;

        // A transaction's: its connection, and how deep (1 for the transaction, more for its savepoints).
        readonly SqliteConnection? tx;
        readonly int depth;

        /// <summary>The database's file.</summary>
        public string File { get; }

        DB(string file, string connectionString, bool synchronousNormal)
        {
            File = file;
            this.connectionString = connectionString;
            this.synchronousNormal = synchronousNormal;
            idle = [];
        }

        DB(string file, SqliteConnection tx, int depth)
        {
            File = file;
            this.tx = tx;
            this.depth = depth;
        }

        /// <summary>Whether this is the DB of a transaction.</summary>
        public bool InTransaction => tx is not null;

        /// <summary>SQLite through e_sqlite3 (linked into the binary, or beside it for the tests), once.</summary>
        public static void Init()
        {
            lock (InitLock)
            {
                if (initialized)
                {
                    return;
                }
                raw.SetProvider(new SQLite3Provider_e_sqlite3());
                initialized = true;
            }
        }

        /// <summary>Opens the database file, made when it is not there (not its folder), as Laravel Go's SQLite driver
        /// opens it: foreign keys enforced, a five-second busy timeout, write transactions that take the write lock at
        /// once (BEGIN IMMEDIATE), double-quoted names never read as text, and the write-ahead log; with
        /// synchronousNormal, synchronous(NORMAL) on each connection too (package app: a commit waits for no fsync).</summary>
        public static DB Open(string file, bool synchronousNormal = true)
        {
            Init();
            var builder = new SqliteConnectionStringBuilder
            {
                DataSource = file,
                Mode = SqliteOpenMode.ReadWriteCreate,
                Pooling = false,
                ForeignKeys = true,
                DefaultTimeout = (int)BusyTimeout.TotalSeconds,
            };
            var d = new DB(file, builder.ToString(), synchronousNormal);
            // The first connection opens (and makes) the file now, as sql.Open's first query would.
            d.Return(d.Rent());
            return d;
        }

        SqliteConnection Rent()
        {
            ObjectDisposedException.ThrowIf(closed, this);
            if (idle!.TryTake(out var c))
            {
                return c;
            }
            c = new SqliteConnection(connectionString);
            try
            {
                c.Open();
                raw.sqlite3_db_config(c.Handle, DbConfigDqsDml, 0, out _);
                raw.sqlite3_db_config(c.Handle, DbConfigDqsDdl, 0, out _);
                Run(c, "PRAGMA busy_timeout = 5000", null);
                Run(c, "PRAGMA journal_mode = wal", null);
                if (synchronousNormal)
                {
                    Run(c, "PRAGMA synchronous = NORMAL", null);
                }
            }
            catch
            {
                c.Dispose();
                throw;
            }
            return c;
        }

        void Return(SqliteConnection c)
        {
            if (closed || idle!.Count >= MaxIdle)
            {
                c.Dispose();
                return;
            }
            idle.Add(c);
        }

        T With<T>(Func<SqliteConnection, T> work)
        {
            if (tx is not null)
            {
                return work(tx);
            }
            var c = Rent();
            try
            {
                return work(c);
            }
            finally
            {
                Return(c);
            }
        }

        /// <summary>The rows of a query (? placeholders), each read by map.</summary>
        public List<T> Select<T>(string sql, Func<Row, T> map, params object?[] args) => With(c =>
        {
            using var cmd = Command(c, sql, args);
            var list = new List<T>();
            try
            {
                using var reader = cmd.ExecuteReader();
                var row = new Row(reader);
                while (reader.Read())
                {
                    list.Add(map(row));
                }
            }
            catch (SqliteException e)
            {
                throw Wrap(c, sql, e);
            }
            return list;
        });

        /// <summary>The first column of each row of a query: db.Select[T] of a scalar (string, long, int, double, bool,
        /// byte[], or one of them nullable).</summary>
        public List<T> Select<T>(string sql, params object?[] args) => Select(sql, r => r.Get<T>(0), args);

        /// <summary>The first column of the first row: db.SelectOne. NotFoundError when there is no row.</summary>
        public T SelectOne<T>(string sql, params object?[] args)
        {
            var rows = Select<T>(sql, args);
            if (rows.Count == 0)
            {
                throw new NotFoundError();
            }
            return rows[0];
        }

        /// <summary>A statement that changes rows: how many it changed (db.Exec's RowsAffected).</summary>
        public long Exec(string sql, params object?[] args) => With(c =>
        {
            using var cmd = Command(c, sql, args);
            try
            {
                return (long)cmd.ExecuteNonQuery();
            }
            catch (SqliteException e)
            {
                throw Wrap(c, sql, e);
            }
        });

        /// <summary>One or more statements without arguments: db.Unprepared.</summary>
        public void Unprepared(string sql) => With(c =>
        {
            Run(c, sql, null);
            return 0;
        });

        /// <summary>fn in a transaction (BEGIN IMMEDIATE), committed when it returns and rolled back when it throws: db.Transaction.
        /// In a transaction already, a savepoint, as Laravel Go nests them.</summary>
        public void Transaction(Action<DB> fn) => Transaction<int>(d =>
        {
            fn(d);
            return 0;
        });

        /// <summary>db.TransactionValue: fn's value once committed.</summary>
        public T Transaction<T>(Func<DB, T> fn)
        {
            if (tx is not null)
            {
                string name = "trans" + (depth + 1);
                Run(tx, "SAVEPOINT " + name, null);
                var inner = new DB(File, tx, depth + 1);
                T value;
                try
                {
                    value = fn(inner);
                }
                catch
                {
                    Run(tx, "ROLLBACK TO SAVEPOINT " + name, null);
                    Run(tx, "RELEASE SAVEPOINT " + name, null);
                    throw;
                }
                Run(tx, "RELEASE SAVEPOINT " + name, null);
                return value;
            }
            return With(c => Complete(c, fn));
        }

        T Complete<T>(SqliteConnection c, Func<DB, T> fn)
        {
            Run(c, "BEGIN IMMEDIATE", null);
            T value;
            try
            {
                value = fn(new DB(File, c, 1));
            }
            catch
            {
                try
                {
                    Run(c, "ROLLBACK", null);
                }
                catch (QueryError)
                {
                    // SQLite rolled it back itself (a full disk, an interrupt).
                }
                throw;
            }
            Run(c, "COMMIT", null);
            return value;
        }

        /// <summary>fn in a transaction with foreign key checks off, checked once before the commit when check: how
        /// Laravel Go runs a migration on SQLite (sqliteWithoutForeignKeys).</summary>
        internal T WithoutForeignKeys<T>(bool check, Func<DB, T> fn)
        {
            if (tx is not null)
            {
                return Transaction(fn);
            }
            return With(c =>
            {
                Run(c, "pragma foreign_keys = off", null);
                try
                {
                    return Complete(c, d =>
                    {
                        T value = fn(d);
                        if (check)
                        {
                            var violations = d.Select("select \"table\", parent from pragma_foreign_key_check", r => (r.Str("table"), r.Str("parent")));
                            if (violations.Count > 0)
                            {
                                throw new GoError($"db: the change leaves rows in `{violations[0].Item1}` that refer to rows missing from `{violations[0].Item2}`");
                            }
                        }
                        return value;
                    });
                }
                finally
                {
                    Run(c, "pragma foreign_keys = on", null);
                }
            });
        }

        static SqliteCommand Command(SqliteConnection c, string sql, object?[]? args)
        {
            var cmd = c.CreateCommand();
            cmd.CommandText = args is { Length: > 0 } ? Numbered(sql) : sql;
            cmd.CommandTimeout = (int)BusyTimeout.TotalSeconds;
            if (args is null)
            {
                return cmd;
            }
            for (int i = 0; i < args.Length; i++)
            {
                var p = cmd.CreateParameter();
                // ? placeholders are numbered from 1 as SQLite numbers them.
                p.ParameterName = "?" + (i + 1).ToString(System.Globalization.CultureInfo.InvariantCulture);
                p.Value = Bind(args[i]);
                cmd.Parameters.Add(p);
            }
            return cmd;
        }

        static readonly System.Collections.Concurrent.ConcurrentDictionary<string, string> numbered = new(StringComparer.Ordinal);

        /// <summary>sql with each ? written as the ?N SQLite numbers it as (the first 1, each next one more than the
        /// largest before it), so that Microsoft.Data.Sqlite, which binds by name, binds them as modernc's driver binds
        /// them by position. What is inside a string, a quoted name or a comment is left as it is.</summary>
        internal static string Numbered(string sql) => numbered.GetOrAdd(sql, static sql =>
        {
            if (!sql.Contains('?', StringComparison.Ordinal))
            {
                return sql;
            }
            var b = new System.Text.StringBuilder(sql.Length + 8);
            int largest = 0;
            for (int i = 0; i < sql.Length; i++)
            {
                char ch = sql[i];
                switch (ch)
                {
                    case '\'' or '"' or '`':
                    {
                        int end = sql.IndexOf(ch, i + 1);
                        end = end < 0 ? sql.Length - 1 : end;
                        b.Append(sql, i, end - i + 1);
                        i = end;
                        continue;
                    }
                    case '[':
                    {
                        int end = sql.IndexOf(']', i + 1);
                        end = end < 0 ? sql.Length - 1 : end;
                        b.Append(sql, i, end - i + 1);
                        i = end;
                        continue;
                    }
                    case '-' when i + 1 < sql.Length && sql[i + 1] == '-':
                    {
                        int end = sql.IndexOf('\n', i);
                        end = end < 0 ? sql.Length - 1 : end;
                        b.Append(sql, i, end - i + 1);
                        i = end;
                        continue;
                    }
                    case '/' when i + 1 < sql.Length && sql[i + 1] == '*':
                    {
                        int end = sql.IndexOf("*/", i + 2, StringComparison.Ordinal);
                        end = end < 0 ? sql.Length - 1 : end + 1;
                        b.Append(sql, i, end - i + 1);
                        i = end;
                        continue;
                    }
                    case '?':
                    {
                        int j = i + 1;
                        while (j < sql.Length && char.IsAsciiDigit(sql[j]))
                        {
                            j++;
                        }
                        if (j > i + 1)
                        {
                            largest = Math.Max(largest, int.Parse(sql.AsSpan(i + 1, j - i - 1), System.Globalization.CultureInfo.InvariantCulture));
                            b.Append(sql, i, j - i);
                            i = j - 1;
                            continue;
                        }
                        largest++;
                        b.Append('?').Append(largest.ToString(System.Globalization.CultureInfo.InvariantCulture));
                        continue;
                    }
                    default:
                        b.Append(ch);
                        continue;
                }
            }
            return b.ToString();
        });

        /// <summary>A Go value as modernc's driver binds it: bool as 1 or 0, null as NULL.</summary>
        static object Bind(object? v) => v switch
        {
            null => DBNull.Value,
            bool b => b ? 1L : 0L,
            int n => (long)n,
            _ => v,
        };

        static void Run(SqliteConnection c, string sql, object?[]? args)
        {
            using var cmd = Command(c, sql, args);
            try
            {
                cmd.ExecuteNonQuery();
            }
            catch (SqliteException e)
            {
                throw Wrap(c, sql, e);
            }
        }

        /// <summary>A failed query as Laravel Go's QueryError writes it ("&lt;SQLite's message&gt; (SQL: &lt;query&gt;)"),
        /// SQLite's message as modernc writes it ("&lt;errstr&gt;: &lt;errmsg&gt; (&lt;code&gt;)").</summary>
        static QueryError Wrap(SqliteConnection c, string sql, SqliteException e)
        {
            int code = e.SqliteExtendedErrorCode;
            string errstr = raw.sqlite3_errstr(e.SqliteErrorCode).utf8_to_string() ?? "";
            string errmsg = raw.sqlite3_errmsg(c.Handle).utf8_to_string() ?? "";
            string message = errmsg == "" || errmsg == errstr ? $"{errstr} ({code})" : $"{errstr}: {errmsg} ({code})";
            return new QueryError($"{message} (SQL: {sql})", code, e) { Err = message };
        }

        /// <summary>Closes the connections; a transaction's DB closes nothing.</summary>
        public void Dispose()
        {
            if (tx is not null || closed)
            {
                return;
            }
            closed = true;
            while (idle!.TryTake(out var c))
            {
                c.Dispose();
            }
        }
    }

    /// <summary>A row of a query, read by its columns' names or numbers.</summary>
    public sealed class Row(SqliteDataReader reader)
    {
        public int Ordinal(string column) => reader.GetOrdinal(column);

        public bool IsNull(string column) => reader.IsDBNull(reader.GetOrdinal(column));

        public string Str(string column) => Get<string>(reader.GetOrdinal(column));

        public string? StrOrNull(string column) => Get<string?>(reader.GetOrdinal(column));

        public long Long(string column) => Get<long>(reader.GetOrdinal(column));

        public long? LongOrNull(string column) => Get<long?>(reader.GetOrdinal(column));

        public double Double(string column) => Get<double>(reader.GetOrdinal(column));

        /// <summary>A column as the Go type T is scanned from it.</summary>
        public T Get<T>(int i)
        {
            if (reader.IsDBNull(i))
            {
                if (default(T) is null)
                {
                    return default!;
                }
                throw new GoError($"sql: Scan error on column index {i}, name \"{reader.GetName(i)}\": converting NULL to {typeof(T).Name.ToLowerInvariant()} is unsupported");
            }
            Type t = Nullable.GetUnderlyingType(typeof(T)) ?? typeof(T);
            object v;
            if (t == typeof(string))
            {
                v = reader.GetString(i);
            }
            else if (t == typeof(long))
            {
                v = reader.GetInt64(i);
            }
            else if (t == typeof(int))
            {
                v = reader.GetInt32(i);
            }
            else if (t == typeof(double))
            {
                v = reader.GetDouble(i);
            }
            else if (t == typeof(bool))
            {
                v = reader.GetInt64(i) != 0;
            }
            else if (t == typeof(byte[]))
            {
                v = (byte[])reader.GetValue(i);
            }
            else if (t == typeof(object))
            {
                v = reader.GetValue(i);
            }
            else
            {
                throw new NotSupportedException($"db: cannot read a column as {typeof(T)}");
            }
            return (T)v;
        }
    }
}
