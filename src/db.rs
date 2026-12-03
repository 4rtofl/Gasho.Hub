//! hub.db, kept so that the TypeScript gasho-hub still opens it (Gasho.Hub#4, "版の決まり"):
//!
//! 1. user_version is kept at 7 or above. Below 2, the TypeScript gasho-hub takes the file for schema 1 and drops the
//!    machines, the events and the notifications.
//! 2. The rules of the TypeScript gasho-hub go on: a change that only adds raises user_version; one that an older
//!    gasho-hub must not open writes the lowest schema that may open the file (min_schema in meta). A gasho-hub refuses
//!    a file whose min_schema is above its own schema, rather than spoil it.
//!
//! The migrations are run here, not by Laravel Rust's `migrate` command, which would read a schema dump first on a
//! database that no migration has run on.
use laravel::db::{AnyConnection, Migrations};
use laravel_database::db::migrations::Migrator;

/// The schema this gasho-hub writes (PRAGMA user_version). The TypeScript gasho-hub's was 7.
pub const SCHEMA_VERSION: i64 = 7;

/// Refuses a database that only a newer gasho-hub may open, as the TypeScript gasho-hub does, with its message.
///
/// # Errors
///
/// When min_schema in meta is above [`SCHEMA_VERSION`], or the database cannot be read.
pub async fn check_min_schema(db: &AnyConnection) -> laravel::Result<()> {
    if !db.schema().has_table("meta").await? {
        return Ok(());
    }
    let min: Option<String> = db
        .query("SELECT value FROM meta WHERE key = 'min_schema'")
        .scalar()
        .await?;
    let min = min.and_then(|m| m.parse::<i64>().ok()).unwrap_or(0);
    if min > SCHEMA_VERSION {
        return Err(laravel::abort_with(
            500,
            format!(
                "このデータベースは、schema {min} 以上の新しい Gasho サーバーでしか開けません（この版は schema {SCHEMA_VERSION}）。Gasho サーバーを新しい版に戻してください。"
            ),
        ));
    }
    Ok(())
}

/// The user_version of the database.
///
/// # Errors
///
/// When the database cannot be read.
pub async fn user_version(db: &AnyConnection) -> laravel::Result<i64> {
    Ok(db.query("PRAGMA user_version").scalar().await?.unwrap_or(0))
}

/// Opens the database for this gasho-hub: refuses one that is too new, keeps the write-ahead log the TypeScript
/// gasho-hub uses, and runs the migrations that have not run. Returns how many ran.
///
/// # Errors
///
/// When the database is too new, cannot be read, or a migration fails.
pub async fn migrate(db: &AnyConnection, migrations: &Migrations) -> laravel::Result<usize> {
    check_min_schema(db).await?;
    db.query("PRAGMA journal_mode = WAL").unprepared().await?;
    let ran = Migrator {
        connection: db.clone(),
        migrations,
    }
    .migrate(|_| {})
    .await?;
    let version = user_version(db).await?;
    if version < 7 {
        return Err(laravel::abort_with(
            500,
            format!(
                "hub.db の user_version が {version} です。7 より小さいと、TypeScript 版の gasho-hub がマシン・イベント・通知を消します。"
            ),
        ));
    }
    Ok(ran)
}

/// A consistent copy of the database in `to` (a file that is not there), while it is in use: SQLite's VACUUM INTO,
/// which keeps user_version. An update checks the new version on one and keeps one from before it (self_update.rs).
///
/// # Errors
///
/// When the copy cannot be written.
pub async fn copy_to(db: &AnyConnection, to: &std::path::Path) -> laravel::Result<()> {
    let file = to.to_string_lossy().replace('\'', "''");
    db.query(laravel_database::db::sqlx::AssertSqlSafe(format!(
        "VACUUM INTO '{file}'"
    )))
    .unprepared()
    .await?;
    Ok(())
}
