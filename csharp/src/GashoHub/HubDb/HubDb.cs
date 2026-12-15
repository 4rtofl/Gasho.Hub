// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package hubdb opens hub.db, kept so that the TypeScript gasho-hub still opens it (Gasho.Hub#4, "版の決まり"), as
// go/internal/hubdb does:
//
//  1. user_version is kept at 7 or above. Below 2, the TypeScript gasho-hub takes the file for schema 1 and drops the
//     machines, the events and the notifications.
//  2. The rules of the TypeScript gasho-hub go on: a change that only adds raises user_version; one that an older
//     gasho-hub must not open writes the lowest schema that may open the file (min_schema in meta). A gasho-hub refuses
//     a file whose min_schema is above its own schema, rather than spoil it.
//
// The migrations are run here, through db.Migrator, as Laravel Go's are.

namespace Gasho.Hub.HubDb;

using Gasho.Hub.Db;
using static Gasho.Hub.Db.db;

public static class hubdb
{
    /// <summary>The schema this gasho-hub writes (PRAGMA user_version). The TypeScript gasho-hub's was 7; 8 adds the
    /// column event of events, and its index; 9, the headings of the worktrees; 10, the On/Off of the Beta features; 11,
    /// the arrangement of the sidebar's items; 12, the policies of the Senjus (migrations).</summary>
    public const long SchemaVersion = 12;

    /// <summary>Refuses a database that only a newer gasho-hub may open, as the TypeScript gasho-hub does, with its
    /// message.</summary>
    public static void CheckMinSchema(DB ctx)
    {
        if (Select<string>(ctx, "SELECT name FROM sqlite_master WHERE type = 'table' AND name = 'meta'").Count == 0)
        {
            return;
        }
        var values = Select<string>(ctx, "SELECT value FROM meta WHERE key = 'min_schema'");
        long min = 0;
        if (values.Count > 0)
        {
            min = strconv.ParseInt(values[0]) ?? 0;
        }
        if (min > SchemaVersion)
        {
            throw new GoError($"このデータベースは、schema {min} 以上の新しい Gasho サーバーでしか開けません（この版は schema {SchemaVersion}）。Gasho サーバーを新しい版に戻してください。");
        }
    }

    /// <summary>The user_version of the database.</summary>
    public static long UserVersion(DB ctx) => SelectOne<long>(ctx, "PRAGMA user_version");

    /// <summary>Opens the database ctx for this gasho-hub: refuses one that is too new, keeps the write-ahead log the
    /// TypeScript gasho-hub uses, and runs the migrations that have not run. It returns how many ran.</summary>
    public static int Migrate(DB ctx, IReadOnlyList<Migration> migrations)
    {
        CheckMinSchema(ctx);
        Unprepared(ctx, "PRAGMA journal_mode = WAL");
        int ran = new Migrator(ctx, migrations).Migrate();
        long version = UserVersion(ctx);
        if (version < 7)
        {
            throw new GoError($"hub.db の user_version が {version} です。7 より小さいと、TypeScript 版の gasho-hub がマシン・イベント・通知を消します。");
        }
        return ran;
    }
}
