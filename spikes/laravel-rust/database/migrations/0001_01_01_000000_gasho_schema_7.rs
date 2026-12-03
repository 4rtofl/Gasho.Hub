// The tables of schema 7 of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57, apps/hub/src/store.ts), made only where
// they are not there yet, so that an existing hub.db is opened as it is (Gasho.Hub#4, plan A). user_version is raised
// to 7 and never lowered: below 2, the TypeScript gasho-hub would drop the machines, the events and the notifications.
use laravel::db::AnyTransaction;

const SCHEMA_7: &str = "
CREATE TABLE IF NOT EXISTS meta (key TEXT PRIMARY KEY, value TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS devices (
  id TEXT PRIMARY KEY, kind TEXT NOT NULL, name TEXT NOT NULL, token_hash TEXT NOT NULL,
  created_at INTEGER NOT NULL, last_seen_at INTEGER, revoked_at INTEGER);
CREATE TABLE IF NOT EXISTS pairing_codes (
  code_hash TEXT PRIMARY KEY, created_at INTEGER NOT NULL, expires_at INTEGER NOT NULL, used_at INTEGER, created_by TEXT);
CREATE TABLE IF NOT EXISTS machines (id TEXT PRIMARY KEY, last_seen INTEGER NOT NULL, daemon_version TEXT, sessions TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS events (id INTEGER PRIMARY KEY AUTOINCREMENT, at INTEGER NOT NULL, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS events_at ON events(at);
CREATE TABLE IF NOT EXISTS notifications (id TEXT PRIMARY KEY, at INTEGER NOT NULL, read INTEGER NOT NULL DEFAULT 0, data TEXT NOT NULL);
CREATE INDEX IF NOT EXISTS notifications_at ON notifications(at);
CREATE TABLE IF NOT EXISTS plugins (id TEXT PRIMARY KEY, enabled INTEGER NOT NULL, machines TEXT NOT NULL);
CREATE TABLE IF NOT EXISTS plugin_settings (plugin TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (plugin, key));
CREATE TABLE IF NOT EXISTS plugin_shared (plugin TEXT NOT NULL, key TEXT NOT NULL, value TEXT NOT NULL, PRIMARY KEY (plugin, key));
CREATE TABLE IF NOT EXISTS push_subscriptions (
  endpoint TEXT PRIMARY KEY, device_id TEXT NOT NULL, p256dh TEXT NOT NULL, auth TEXT NOT NULL, kinds TEXT NOT NULL, created_at INTEGER NOT NULL);
CREATE INDEX IF NOT EXISTS push_subscriptions_device ON push_subscriptions(device_id);
CREATE TABLE IF NOT EXISTS token_days (machine TEXT NOT NULL, day TEXT NOT NULL, tokens INTEGER NOT NULL, PRIMARY KEY (machine, day));
CREATE TABLE IF NOT EXISTS worktree_names (machine TEXT NOT NULL, path TEXT NOT NULL, name TEXT NOT NULL, PRIMARY KEY (machine, path));
";

pub async fn migrate(tx: &mut AnyTransaction<'_>) -> laravel::Result<()> {
    tx.query(SCHEMA_7).unprepared().await?;
    let version: Option<i64> = tx.query("PRAGMA user_version").scalar().await?;
    if version.unwrap_or(0) < 7 {
        tx.query("PRAGMA user_version = 7").unprepared().await?;
    }
    Ok(())
}
