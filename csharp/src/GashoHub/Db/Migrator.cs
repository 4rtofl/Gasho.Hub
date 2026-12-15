// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

namespace Gasho.Hub.Db;

public static partial class db
{
    /// <summary>A schema change run once, in name order, and recorded in the migrations table: Laravel Go's db.Migration.
    /// Run gets the DB of the transaction that records it too, so both roll back together.</summary>
    public sealed record Migration(string Name, Action<DB> Run);

    /// <summary>Runs the migrations that have not run: Laravel Go's db.Migrator on SQLite, with its table (the columns of
    /// Laravel's: id, migration, batch), so that the Go gasho-hub and this one take each other's hub.db.</summary>
    public sealed class Migrator(DB DB, IReadOnlyList<Migration> Migrations)
    {
        const string Table = "migrations";

        /// <summary>Laravel Go's SQLite grammar writes the table so (Blueprint: Increments, String, Integer).</summary>
        const string CreateTable = "create table \"migrations\" (\"id\" integer primary key autoincrement not null, \"migration\" varchar not null, \"batch\" integer not null)";

        /// <summary>Called with each migration's name just before it runs.</summary>
        public Action<string>? Starting { get; init; }

        /// <summary>Runs every pending migration in name order, all in one batch, each in a transaction of its own with
        /// foreign key checks off (checked before the commit); how many ran. A failure stops it, the ones before kept.</summary>
        public int Migrate()
        {
            Check();
            if (DB.InTransaction)
            {
                throw new GoError("db: migrations need a connection pool, but this DB is a transaction");
            }
            CreateTableIfMissing();
            var ran = Ran();
            long batch = 1;
            foreach (var record in ran.Values)
            {
                batch = Math.Max(batch, record + 1);
            }
            int count = 0;
            foreach (var migration in Migrations.OrderBy(m => m.Name, StringComparer.Ordinal))
            {
                if (ran.ContainsKey(migration.Name))
                {
                    continue;
                }
                Starting?.Invoke(migration.Name);
                try
                {
                    bool done = DB.WithoutForeignKeys(true, tx =>
                    {
                        // Read again under the write lock: another process may have run it meanwhile.
                        if (tx.Select<long>("select count(*) from \"migrations\" where \"migration\" = ?", migration.Name)[0] > 0)
                        {
                            return false;
                        }
                        migration.Run(tx);
                        tx.Exec("insert into \"migrations\" (\"migration\", \"batch\") values (?, ?)", migration.Name, batch);
                        return true;
                    });
                    if (done)
                    {
                        count++;
                    }
                }
                catch (Exception e)
                {
                    throw new MigrationError($"migration `{migration.Name}` failed: {e.Message}", e);
                }
            }
            return count;
        }

        void Check()
        {
            var seen = new HashSet<string>(StringComparer.Ordinal);
            foreach (var m in Migrations)
            {
                if (m.Name == "")
                {
                    throw new GoError("db: a migration has no name");
                }
                if (!seen.Add(m.Name))
                {
                    throw new GoError($"db: two migrations are named `{m.Name}`");
                }
            }
        }

        void CreateTableIfMissing() => DB.Transaction(tx =>
        {
            if (tx.Select<long>("select count(*) from sqlite_master where type = 'table' and name = ?", Table)[0] > 0)
            {
                return;
            }
            tx.Unprepared(CreateTable);
        });

        Dictionary<string, long> Ran()
        {
            var ran = new Dictionary<string, long>(StringComparer.Ordinal);
            foreach (var (name, batch) in DB.Select("select \"migration\", \"batch\" from \"migrations\" order by \"id\" asc", r => (r.Str("migration"), r.Long("batch"))))
            {
                ran[name] = batch;
            }
            return ran;
        }
    }

    /// <summary>A migration that failed: "migration `name` failed: why".</summary>
    public class MigrationError(string message, Exception inner) : GoError(message, inner);
}
