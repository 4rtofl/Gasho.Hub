//! Gasho.Hub#4, "hub.db の版を守るテスト（CI）": the Rust side. The migrations of this gasho-hub must keep the two rules of
//! "版の決まり" (src/db.rs), so that the TypeScript gasho-hub still opens hub.db after it.
//!
//! 1. An empty database gets the tables of schema 7, and user_version SCHEMA_VERSION (7 or above).
//! 2. A hub.db with data in every table, made by the TypeScript gasho-hub (tests/hub-db/seed.ts), keeps its rows, and
//!    its user_version does not go down.
//! 3. Migrating again changes nothing.
//! 4. Run one at a time, no migration leaves user_version below 7 or lowers it.
//! 5. Against the schema of each earlier release (tests/schema/<version>.json), a table or column that is gone or
//!    changed needs min_schema raised above that release's schema.
//! 6. A database whose min_schema is above SCHEMA_VERSION is refused, and left as it was.
//!
//! With HUB_DB_DIR, the databases of 1, 2 and 6 are left there with their manifests (<name>.db.json), for the
//! TypeScript gasho-hub to open next (tests/hub-db/ts-opens.test.ts). Tests 2 and 6 run Node 24 to make the hub.db.
use std::collections::BTreeMap;
use std::path::{Path, PathBuf};
use std::process::Command;

use gasho_hub::{app, db};
use laravel::db::sqlx::AssertSqlSafe;
use laravel::db::{AnyConnection, Migrations};
use laravel_database::db::migrations::Migrator;
use serde_json::Value;

type Schema = BTreeMap<String, Vec<(String, String, bool, i64)>>;

fn root() -> PathBuf {
    PathBuf::from(env!("CARGO_MANIFEST_DIR"))
}

/// A folder of the test's own.
fn temp(name: &str) -> PathBuf {
    let dir = std::env::temp_dir().join(format!("gasho-hub-db-{}-{name}", std::process::id()));
    let _ = std::fs::remove_dir_all(&dir);
    std::fs::create_dir_all(&dir).unwrap();
    dir
}

/// Runs `work` on the database `file`, inside an application on it.
async fn on<T>(file: &Path, work: impl AsyncFnOnce(AnyConnection) -> laravel::Result<T>) -> T {
    let app = app::configure(file).create();
    let result = app.scope(async || work(laravel::db::default_connection()?).await).await;
    match result {
        Ok(v) => v,
        Err(e) => panic!("{}: {e}", file.display()),
    }
}

/// A hub.db of the TypeScript gasho-hub with data in every table, and its manifest.
fn seeded(dir: &Path) -> (PathBuf, Value) {
    let file = dir.join("seeded.db");
    let out = Command::new("node")
        .arg(root().join("tests/hub-db/seed.ts"))
        .arg(&file)
        .current_dir(root())
        .output()
        .expect("Node 24 runs tests/hub-db/seed.ts");
    assert!(
        out.status.success(),
        "seed.ts: {}",
        String::from_utf8_lossy(&out.stderr)
    );
    let manifest = std::fs::read_to_string(file.with_extension("db.json")).unwrap();
    (file, serde_json::from_str(&manifest).unwrap())
}

async fn count(db: &AnyConnection, table: &str) -> i64 {
    db.query(AssertSqlSafe(format!("SELECT count(*) FROM \"{table}\"")))
        .scalar()
        .await
        .unwrap()
        .unwrap_or(0)
}

async fn tables(db: &AnyConnection) -> Vec<String> {
    let rows = db
        .query("SELECT name FROM sqlite_master WHERE type = 'table' AND name NOT LIKE 'sqlite_%' AND name <> 'migrations' ORDER BY name")
        .select()
        .await
        .unwrap();
    rows.iter().map(|r| r.try_get::<String>("name").unwrap()).collect()
}

async fn schema(db: &AnyConnection) -> Schema {
    let mut out = Schema::new();
    for table in tables(db).await {
        let rows = db
            .query(AssertSqlSafe(format!("PRAGMA table_info(\"{table}\")")))
            .select()
            .await
            .unwrap();
        let columns = rows
            .iter()
            .map(|c| {
                (
                    c.try_get("name").unwrap(),
                    c.try_get("type").unwrap(),
                    c.try_get::<i64>("notnull").unwrap() == 1,
                    c.try_get("pk").unwrap(),
                )
            })
            .collect();
        out.insert(table, columns);
    }
    out
}

async fn counts(db: &AnyConnection) -> BTreeMap<String, i64> {
    let mut out = BTreeMap::new();
    for table in tables(db).await {
        let n = count(db, &table).await;
        out.insert(table, n);
    }
    out
}

async fn min_schema(db: &AnyConnection) -> i64 {
    let v: Option<String> = db
        .query("SELECT value FROM meta WHERE key = 'min_schema'")
        .scalar()
        .await
        .unwrap();
    v.and_then(|v| v.parse().ok()).unwrap_or(0)
}

/// Leaves a database in HUB_DB_DIR as `name`, with its manifest, for the TypeScript gasho-hub to open.
async fn leave(file: &Path, name: &str, manifest: &Value) {
    let Some(dir) = std::env::var_os("HUB_DB_DIR").map(PathBuf::from) else {
        return;
    };
    // Into the file itself, so that a copy of it is the whole database.
    on(file, async |db| {
        db.query("PRAGMA wal_checkpoint(TRUNCATE)")
            .unprepared()
            .await
            .map(|_| ())
    })
    .await;
    std::fs::create_dir_all(&dir).unwrap();
    std::fs::copy(file, dir.join(name)).unwrap();
    std::fs::write(
        dir.join(format!("{name}.json")),
        serde_json::to_string_pretty(manifest).unwrap(),
    )
    .unwrap();
}

fn empty_manifest() -> Value {
    serde_json::json!({
        "expect": "opens", "userVersion": 7, "devices": [], "machines": [], "events": 0, "notifications": [],
        "plugins": [], "push": [], "tokenDays": {}, "meta": {}
    })
}

/// The schema of an earlier release, from tests/schema/<version>.json.
fn release_schema(file: &Path) -> (i64, Schema) {
    let v: Value = serde_json::from_str(&std::fs::read_to_string(file).unwrap()).unwrap();
    let mut out = Schema::new();
    for (table, columns) in v["tables"].as_object().unwrap() {
        let columns = columns
            .as_array()
            .unwrap()
            .iter()
            .map(|c| {
                (
                    c["name"].as_str().unwrap().to_owned(),
                    c["type"].as_str().unwrap().to_owned(),
                    c["notnull"].as_bool().unwrap(),
                    c["pk"].as_i64().unwrap(),
                )
            })
            .collect();
        out.insert(table.clone(), columns);
    }
    (v["schema"].as_i64().unwrap(), out)
}

#[tokio::test]
async fn an_empty_database_gets_the_tables_of_schema_7() {
    let file = temp("empty").join("empty.db");
    let migrations = app::migrations();
    let (version, got) = on(&file, async |db| {
        db::migrate(&db, &migrations).await?;
        Ok((db::user_version(&db).await?, schema(&db).await))
    })
    .await;
    const { assert!(db::SCHEMA_VERSION >= 7) };
    assert_eq!(version, db::SCHEMA_VERSION);
    let (_, ts) = release_schema(&root().join("tests/schema/0.28.1.json"));
    for (table, columns) in &ts {
        assert_eq!(
            got.get(table),
            Some(columns),
            "table {table} as the TypeScript gasho-hub 0.28.1 makes it"
        );
    }
    leave(&file, "empty.db", &empty_manifest()).await;
}

#[tokio::test]
async fn a_hub_db_of_the_typescript_gasho_hub_keeps_its_rows_and_its_version() {
    let (file, manifest) = seeded(&temp("seeded"));
    let migrations = app::migrations();
    let (before_version, before) = on(&file, async |db| Ok((db::user_version(&db).await?, counts(&db).await))).await;
    let (ran, after_version, after) = on(&file, async |db| {
        let ran = db::migrate(&db, &migrations).await?;
        Ok((ran, db::user_version(&db).await?, counts(&db).await))
    })
    .await;
    assert!(ran > 0, "the migrations ran on it");
    assert!(
        after_version >= before_version,
        "user_version went down from {before_version} to {after_version}"
    );
    for (table, n) in &before {
        assert_eq!(after.get(table), Some(n), "rows of {table}");
    }
    leave(&file, "seeded.db", &manifest).await;
}

#[tokio::test]
async fn migrating_again_changes_nothing() {
    let (file, _) = seeded(&temp("again"));
    let migrations = app::migrations();
    let state = async |db: &AnyConnection| {
        let ran: Vec<(String, i64)> = db
            .query("SELECT migration, batch FROM migrations ORDER BY id")
            .select()
            .await?
            .iter()
            .map(|r| (r.try_get("migration").unwrap(), r.try_get("batch").unwrap()))
            .collect();
        Ok::<_, laravel::Error>((db::user_version(db).await?, schema(db).await, counts(db).await, ran))
    };
    let first = on(&file, async |db| {
        db::migrate(&db, &migrations).await?;
        state(&db).await
    })
    .await;
    let (ran, second) = on(&file, async |db| {
        let ran = db::migrate(&db, &migrations).await?;
        Ok((ran, state(&db).await?))
    })
    .await;
    assert_eq!(ran, 0);
    assert_eq!(first, second);
}

#[tokio::test]
async fn no_migration_leaves_user_version_below_7_or_lowers_it() {
    let all = app::migrations();
    let steps: Vec<_> = all.by_name().into_values().copied().collect();
    assert!(!steps.is_empty());
    let (seeded_file, _) = seeded(&temp("steps-seeded"));
    for file in [temp("steps-empty").join("empty.db"), seeded_file] {
        let mut last = on(&file, async |db| db::user_version(&db).await).await;
        for k in 1..=steps.len() {
            let some = Migrations::__new(0, false, steps[..k].to_vec());
            let version = on(&file, async |db| {
                Migrator {
                    connection: db.clone(),
                    migrations: &some,
                }
                .migrate(|_| {})
                .await?;
                db::user_version(&db).await
            })
            .await;
            assert!(
                version >= 7,
                "{}: user_version {version} after {k} migrations",
                file.display()
            );
            assert!(
                version >= last,
                "{}: user_version went down from {last} to {version}",
                file.display()
            );
            last = version;
        }
    }
}

#[tokio::test]
async fn a_table_or_column_gone_or_changed_needs_min_schema_raised() {
    let file = temp("schema").join("schema.db");
    let migrations = app::migrations();
    let (now, min) = on(&file, async |db| {
        db::migrate(&db, &migrations).await?;
        Ok((schema(&db).await, min_schema(&db).await))
    })
    .await;
    let mut releases: Vec<_> = std::fs::read_dir(root().join("tests/schema"))
        .unwrap()
        .map(|e| e.unwrap().path())
        .collect();
    releases.sort();
    assert!(!releases.is_empty(), "tests/schema has no release");
    for release in releases {
        let (release_version, then) = release_schema(&release);
        let mut changes = Vec::new();
        for (table, columns) in &then {
            let Some(current) = now.get(table) else {
                changes.push(format!("table {table} is gone"));
                continue;
            };
            for column in columns {
                match current.iter().find(|c| c.0 == column.0) {
                    None => changes.push(format!("column {table}.{} is gone", column.0)),
                    Some(c) if c != column => {
                        changes.push(format!("column {table}.{} changed: {column:?} → {c:?}", column.0))
                    }
                    Some(_) => {}
                }
            }
        }
        assert!(
            changes.is_empty() || min > release_version,
            "{}: the release with schema {release_version} would open this hub.db and not know what changed ({}); \
             write min_schema above {release_version} in meta, or keep what it reads",
            release.display(),
            changes.join("; ")
        );
    }
}

#[tokio::test]
async fn a_database_only_a_newer_gasho_hub_may_open_is_refused_and_left_as_it_was() {
    let (file, manifest) = seeded(&temp("newer"));
    let newer = db::SCHEMA_VERSION + 1;
    let migrations = app::migrations();
    let before = on(&file, async |db| {
        db.query("INSERT OR REPLACE INTO meta (key, value) VALUES ('min_schema', ?)")
            .bind(newer.to_string())
            .statement()
            .await?;
        db.query(AssertSqlSafe(format!("PRAGMA user_version = {newer}")))
            .unprepared()
            .await?;
        Ok((schema(&db).await, counts(&db).await))
    })
    .await;
    let app = app::configure(&file).create();
    let refused = app
        .scope(async || db::migrate(&laravel::db::default_connection()?, &migrations).await)
        .await;
    let error = refused
        .expect_err("a database with min_schema above this gasho-hub's schema was opened")
        .to_string();
    assert!(
        error.contains(&format!("schema {newer} 以上の新しい Gasho サーバーでしか開けません")),
        "{error}"
    );
    let after = on(&file, async |db| Ok((schema(&db).await, counts(&db).await))).await;
    assert_eq!(before, after, "refusing it changed the database");
    let mut refuses = manifest;
    refuses["expect"] = "refuses".into();
    leave(&file, "min-schema.db", &refuses).await;
}
