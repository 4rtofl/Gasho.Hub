//! What gasho-hub remembers across restarts, in hub.db: the reads and writes of store.ts of the TypeScript gasho-hub
//! (4rtofl/Gasho 3cbef57), with the same rows, so that either gasho-hub reads what the other wrote. The schema itself
//! is the migrations' (database/migrations, db.rs).
use laravel::db::{AnyConnection, AnyRow};
use serde::Serialize;

use crate::auth::{PAIRING_CODE_TTL_MS, hash_secret, new_pairing_code, new_token, normalize_code, now_ms, same_hash};

pub type Result<T> = laravel::Result<T>;

#[derive(Clone, Copy, Debug, PartialEq, Eq, Serialize)]
#[serde(rename_all = "lowercase")]
pub enum DeviceKind {
    Browser,
    Machine,
}

impl DeviceKind {
    pub fn as_str(self) -> &'static str {
        match self {
            Self::Browser => "browser",
            Self::Machine => "machine",
        }
    }

    pub fn parse(s: &str) -> Option<Self> {
        match s {
            "browser" => Some(Self::Browser),
            "machine" => Some(Self::Machine),
            _ => None,
        }
    }
}

/// A registered browser or working server (DeviceInfo of the protocol, and when it was revoked).
#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct Device {
    pub id: String,
    pub kind: DeviceKind,
    pub name: String,
    pub created_at: i64,
    #[serde(skip_serializing_if = "Option::is_none")]
    pub last_seen_at: Option<i64>,
    #[serde(skip)]
    pub revoked_at: Option<i64>,
}

fn device(r: &AnyRow) -> Result<Device> {
    let kind: String = r.try_get("kind")?;
    Ok(Device {
        id: r.try_get("id")?,
        // A kind no gasho-hub writes is read as a browser's, which no daemon can then use.
        kind: DeviceKind::parse(&kind).unwrap_or(DeviceKind::Browser),
        name: r.try_get("name")?,
        created_at: r.try_get("created_at")?,
        last_seen_at: r.try_get("last_seen_at")?,
        revoked_at: r.try_get("revoked_at")?,
    })
}

/// A pairing code just issued, and until when it may be used.
#[derive(Clone, Debug, Serialize)]
#[serde(rename_all = "camelCase")]
pub struct PairingCode {
    pub code: String,
    pub expires_at: i64,
}

const EVENT_TTL_MS: i64 = 7 * 24 * 3_600_000;
const NOTIFICATION_TTL_MS: i64 = 30 * 24 * 3_600_000;

#[derive(Clone)]
pub struct Store {
    db: AnyConnection,
}

impl Store {
    pub fn new(db: AnyConnection) -> Self {
        Self { db }
    }

    /// The store on the application's database (inside `app.scope` or a request).
    ///
    /// # Errors
    ///
    /// When there is no database.
    pub fn current() -> Result<Self> {
        Ok(Self::new(laravel::db::default_connection()?))
    }

    pub fn connection(&self) -> &AnyConnection {
        &self.db
    }

    // ---- devices ----

    /// Registers a device; the token is given once and only its hash is kept.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn create_device(&self, kind: DeviceKind, name: &str, now: i64) -> Result<(Device, String)> {
        let id = uuid::Uuid::new_v4().to_string();
        let token = new_token();
        self.db
            .query("INSERT INTO devices (id, kind, name, token_hash, created_at) VALUES (?, ?, ?, ?, ?)")
            .bind(id.clone())
            .bind(kind.as_str())
            .bind(name.to_owned())
            .bind(hash_secret(&token))
            .bind(now)
            .statement()
            .await?;
        let device = Device {
            id,
            kind,
            name: name.to_owned(),
            created_at: now,
            last_seen_at: None,
            revoked_at: None,
        };
        Ok((device, token))
    }

    /// The device, if the token is its own and it was not revoked (and, with `kind`, is of that kind).
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn verify_device(&self, id: &str, token: &str, kind: Option<DeviceKind>) -> Result<Option<Device>> {
        let Some(row) = self
            .db
            .query("SELECT * FROM devices WHERE id = ?")
            .bind(id.to_owned())
            .select_one()
            .await?
        else {
            return Ok(None);
        };
        let d = device(&row)?;
        let stored: String = row.try_get("token_hash")?;
        let kind_ok = kind.is_none_or(|k| row.try_get::<String>("kind").is_ok_and(|s| s == k.as_str()));
        if d.revoked_at.is_some() || !kind_ok || !same_hash(&stored, &hash_secret(token)) {
            return Ok(None);
        }
        Ok(Some(d))
    }

    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn get_device(&self, id: &str) -> Result<Option<Device>> {
        let row = self
            .db
            .query("SELECT * FROM devices WHERE id = ?")
            .bind(id.to_owned())
            .select_one()
            .await?;
        row.as_ref().map(device).transpose()
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn touch_device(&self, id: &str, now: i64) -> Result<()> {
        self.db
            .query("UPDATE devices SET last_seen_at = ? WHERE id = ?")
            .bind(now)
            .bind(id.to_owned())
            .update()
            .await?;
        Ok(())
    }

    /// The devices not revoked, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn list_devices(&self) -> Result<Vec<Device>> {
        let rows = self
            .db
            .query("SELECT * FROM devices WHERE revoked_at IS NULL ORDER BY created_at")
            .select()
            .await?;
        rows.iter().map(device).collect()
    }

    /// Of `ids`, those revoked (or gone) since.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn revoked_since(&self, ids: &[String]) -> Result<Vec<String>> {
        let mut out = Vec::new();
        for id in ids {
            let row = self
                .db
                .query("SELECT revoked_at FROM devices WHERE id = ?")
                .bind(id.clone())
                .select_one()
                .await?;
            let revoked = match row {
                None => true,
                Some(r) => r.try_get::<Option<i64>>("revoked_at")?.is_some(),
            };
            if revoked {
                out.push(id.clone());
            }
        }
        Ok(out)
    }

    /// Revokes a device and forgets what was kept for it; false when there is no such device not revoked yet.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn revoke_device(&self, id: &str, now: i64) -> Result<bool> {
        let changed = self
            .db
            .query("UPDATE devices SET revoked_at = ? WHERE id = ? AND revoked_at IS NULL")
            .bind(now)
            .bind(id.to_owned())
            .update()
            .await?;
        if changed == 0 {
            return Ok(false);
        }
        self.db
            .query("DELETE FROM machines WHERE id = ?")
            .bind(id.to_owned())
            .delete()
            .await?;
        self.db
            .query("DELETE FROM token_days WHERE machine = ?")
            .bind(id.to_owned())
            .delete()
            .await?;
        self.db
            .query("DELETE FROM worktree_names WHERE machine = ?")
            .bind(id.to_owned())
            .delete()
            .await?;
        self.db
            .query("DELETE FROM push_subscriptions WHERE device_id = ?")
            .bind(id.to_owned())
            .delete()
            .await?;
        Ok(true)
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn rename_device(&self, id: &str, name: &str) -> Result<bool> {
        let changed = self
            .db
            .query("UPDATE devices SET name = ? WHERE id = ? AND revoked_at IS NULL")
            .bind(name.to_owned())
            .bind(id.to_owned())
            .update()
            .await?;
        Ok(changed > 0)
    }

    // ---- pairing codes ----

    /// Issues a code, valid for 10 minutes; `created_by` is "cli" or "device:<id>".
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn create_pairing_code(&self, created_by: &str, now: i64) -> Result<PairingCode> {
        let code = new_pairing_code();
        let expires_at = now + PAIRING_CODE_TTL_MS;
        self.db
            .query("INSERT INTO pairing_codes (code_hash, created_at, expires_at, created_by) VALUES (?, ?, ?, ?)")
            .bind(hash_secret(&code))
            .bind(now)
            .bind(expires_at)
            .bind(created_by.to_owned())
            .statement()
            .await?;
        Ok(PairingCode { code, expires_at })
    }

    /// Marks the code used: true only for the first use of a code not expired.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn consume_pairing_code(&self, input: &str, now: i64) -> Result<bool> {
        let changed = self
            .db
            .query("UPDATE pairing_codes SET used_at = ? WHERE code_hash = ? AND used_at IS NULL AND expires_at > ?")
            .bind(now)
            .bind(hash_secret(&normalize_code(input)))
            .bind(now)
            .update()
            .await?;
        Ok(changed == 1)
    }

    // ---- meta ----

    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn get_meta(&self, key: &str) -> Result<Option<String>> {
        self.db
            .query("SELECT value FROM meta WHERE key = ?")
            .bind(key.to_owned())
            .scalar()
            .await
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn set_meta(&self, key: &str, value: &str) -> Result<()> {
        self.db
            .query("INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value")
            .bind(key.to_owned())
            .bind(value.to_owned())
            .statement()
            .await?;
        Ok(())
    }

    /// Forgets old events and notifications, and codes expired a day ago.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn prune(&self, now: i64) -> Result<()> {
        self.db
            .query("DELETE FROM events WHERE at < ?")
            .bind(now - EVENT_TTL_MS)
            .delete()
            .await?;
        self.db
            .query("DELETE FROM notifications WHERE at < ?")
            .bind(now - NOTIFICATION_TTL_MS)
            .delete()
            .await?;
        self.db
            .query("DELETE FROM pairing_codes WHERE expires_at < ?")
            .bind(now - 24 * 3_600_000)
            .delete()
            .await?;
        Ok(())
    }
}

// ---- machines, events, notifications, token days, worktree names, Web Push (what the relay keeps) ----

use serde_json::{Map, Value};

/// The first of the 53 weeks the heatmap can show, as a day in Japan Standard Time.
fn first_token_day(now: i64) -> String {
    day_of(now + 9 * 3_600_000 - 370 * 24 * 3_600_000)
}

/// The UTC day of a time, "YYYY-MM-DD".
fn day_of(ms: i64) -> String {
    let days = ms.div_euclid(86_400_000);
    // Civil from days (Howard Hinnant's algorithm).
    let z = days + 719_468;
    let era = z.div_euclid(146_097);
    let doe = z - era * 146_097;
    let yoe = (doe - doe / 1460 + doe / 36_524 - doe / 146_096) / 365;
    let y = yoe + era * 400;
    let doy = doe - (365 * yoe + yoe / 4 - yoe / 100);
    let mp = (5 * doy + 2) / 153;
    let d = doy - (153 * mp + 2) / 5 + 1;
    let m = if mp < 10 { mp + 3 } else { mp - 9 };
    format!("{:04}-{m:02}-{d:02}", if m <= 2 { y + 1 } else { y })
}

/// The records of what the Gasho server was asked to do (relayed commands name their events Gasho:…).
const OPERATION: &str = "json_extract(data, '$.event') GLOB 'Gasho:*'";
const OPERATIONS_MS: i64 = 48 * 3_600_000;
const MIN_OPERATIONS: i64 = 20;
const MAX_OPERATIONS: i64 = 2000;

fn parse_json(text: &str) -> Value {
    serde_json::from_str(text).unwrap_or(Value::Null)
}

/// A number as JavaScript keeps it: a whole number as an integer, else as a float.
fn bind_number(v: &Value) -> Option<NumberArg> {
    let n = v.as_f64()?;
    if n.fract() == 0.0 && n.abs() < 9.0e15 {
        Some(NumberArg::Int(n as i64))
    } else {
        Some(NumberArg::Float(n))
    }
}

enum NumberArg {
    Int(i64),
    Float(f64),
}

impl Store {
    /// Keeps a working server as last seen (its sessions as JSON).
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn save_machine(&self, m: &Map<String, Value>) -> Result<()> {
        let id = m.get("id").and_then(Value::as_str).unwrap_or_default().to_owned();
        let last_seen = m.get("lastSeen").and_then(Value::as_i64).unwrap_or(0);
        let version = m.get("daemonVersion").and_then(Value::as_str).map(str::to_owned);
        let sessions =
            serde_json::to_string(m.get("sessions").unwrap_or(&Value::Array(vec![]))).unwrap_or_else(|_| "[]".into());
        self.db
            .query(
                "INSERT INTO machines (id, last_seen, daemon_version, sessions) VALUES (?, ?, ?, ?)
                 ON CONFLICT(id) DO UPDATE SET last_seen = excluded.last_seen,
                   daemon_version = excluded.daemon_version, sessions = excluded.sessions",
            )
            .bind(id)
            .bind(last_seen)
            .bind(version)
            .bind(sessions)
            .statement()
            .await?;
        Ok(())
    }

    /// The registered working servers as last seen, all disconnected, by name.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn load_machines(&self) -> Result<Vec<Map<String, Value>>> {
        let rows = self
            .db
            .query(
                "SELECT d.id, d.name, m.last_seen, m.daemon_version, m.sessions
                 FROM devices d LEFT JOIN machines m ON m.id = d.id
                 WHERE d.kind = 'machine' AND d.revoked_at IS NULL ORDER BY d.name",
            )
            .select()
            .await?;
        let mut out = Vec::new();
        for r in rows {
            let id: String = r.try_get("id")?;
            let mut m = Map::new();
            m.insert("id".into(), Value::from(id.clone()));
            m.insert("name".into(), Value::from(r.try_get::<String>("name")?));
            m.insert("connected".into(), Value::from(false));
            m.insert(
                "lastSeen".into(),
                Value::from(r.try_get::<Option<i64>>("last_seen")?.unwrap_or(0)),
            );
            if let Some(v) = r.try_get::<Option<String>>("daemon_version")? {
                m.insert("daemonVersion".into(), Value::from(v));
            }
            let sessions = r
                .try_get::<Option<String>>("sessions")?
                .map_or(Value::Array(vec![]), |s| parse_json(&s));
            m.insert("sessions".into(), sessions);
            if let Some(names) = self.worktree_names(&id).await? {
                m.insert("worktreeNames".into(), Value::Object(names));
            }
            out.push(m);
        }
        Ok(out)
    }

    /// The names given to a working server's worktrees, by folder; `None` when none is named.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn worktree_names(&self, machine: &str) -> Result<Option<Map<String, Value>>> {
        let rows = self
            .db
            .query("SELECT path, name FROM worktree_names WHERE machine = ? ORDER BY path")
            .bind(machine.to_owned())
            .select()
            .await?;
        if rows.is_empty() {
            return Ok(None);
        }
        let mut out = Map::new();
        for r in rows {
            out.insert(r.try_get("path")?, Value::from(r.try_get::<String>("name")?));
        }
        Ok(Some(out))
    }

    /// Names a worktree, or takes its name away (`None`).
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn set_worktree_name(&self, machine: &str, path: &str, name: Option<&str>) -> Result<()> {
        match name {
            None => {
                self.db
                    .query("DELETE FROM worktree_names WHERE machine = ? AND path = ?")
                    .bind(machine.to_owned())
                    .bind(path.to_owned())
                    .delete()
                    .await?;
            }
            Some(name) => {
                self.db
                    .query("INSERT INTO worktree_names (machine, path, name) VALUES (?, ?, ?) ON CONFLICT(machine, path) DO UPDATE SET name = excluded.name")
                    .bind(machine.to_owned())
                    .bind(path.to_owned())
                    .bind(name.to_owned())
                    .statement()
                    .await?;
            }
        }
        Ok(())
    }

    /// Replaces the totals of these days of a working server, and forgets the days too old to be shown.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn save_token_days(&self, machine: &str, days: &[(String, i64)], now: i64) -> Result<()> {
        let mut tx = self.db.begin().await?;
        for (day, tokens) in days {
            tx.query("INSERT INTO token_days (machine, day, tokens) VALUES (?, ?, ?) ON CONFLICT(machine, day) DO UPDATE SET tokens = excluded.tokens")
                .bind(machine.to_owned())
                .bind(day.clone())
                .bind(*tokens)
                .statement()
                .await?;
        }
        tx.query("DELETE FROM token_days WHERE day < ?")
            .bind(first_token_day(now))
            .statement()
            .await?;
        tx.commit().await?;
        Ok(())
    }

    /// The last year's tokens per day, by machine, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn token_days(&self, now: i64) -> Result<Map<String, Value>> {
        let rows = self
            .db
            .query("SELECT machine, day, tokens FROM token_days WHERE day >= ? ORDER BY day")
            .bind(first_token_day(now))
            .select()
            .await?;
        let mut out = Map::new();
        for r in rows {
            let machine: String = r.try_get("machine")?;
            let day: String = r.try_get("day")?;
            let tokens: i64 = r.try_get("tokens")?;
            if let Value::Array(list) = out.entry(machine).or_insert_with(|| Value::Array(vec![])) {
                list.push(serde_json::json!([day, tokens]));
            }
        }
        Ok(out)
    }

    /// Keeps a hook event (or an operation's record), as JSON.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn add_event(&self, e: &Value) -> Result<()> {
        let q = self.db.query("INSERT INTO events (at, data) VALUES (?, ?)");
        let q = match bind_number(e.get("at").unwrap_or(&Value::Null)) {
            Some(NumberArg::Int(n)) => q.bind(n),
            Some(NumberArg::Float(n)) => q.bind(n),
            None => q.bind(0i64),
        };
        q.bind(e.to_string()).statement().await?;
        Ok(())
    }

    /// The latest events, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn recent_events(&self, limit: i64) -> Result<Vec<Value>> {
        let rows = self
            .db
            .query("SELECT data FROM events ORDER BY at DESC, id DESC LIMIT ?")
            .bind(limit)
            .select()
            .await?;
        let mut out = rows
            .iter()
            .map(|r| r.try_get::<String>("data").map(|d| parse_json(&d)))
            .collect::<std::result::Result<Vec<_>, _>>()?;
        out.reverse();
        Ok(out)
    }

    /// The records of operations of the last 48 hours, or the latest 20 when fewer, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn recent_operations(&self, now: i64) -> Result<Vec<Value>> {
        let mut rows = self
            .db
            .query(laravel::db::sqlx::AssertSqlSafe(format!(
                "SELECT data FROM events WHERE at >= ? AND {OPERATION} ORDER BY at DESC, id DESC LIMIT ?"
            )))
            .bind(now - OPERATIONS_MS)
            .bind(MAX_OPERATIONS)
            .select()
            .await?;
        if (rows.len() as i64) < MIN_OPERATIONS {
            rows = self
                .db
                .query(laravel::db::sqlx::AssertSqlSafe(format!(
                    "SELECT data FROM events WHERE {OPERATION} ORDER BY at DESC, id DESC LIMIT ?"
                )))
                .bind(MIN_OPERATIONS)
                .select()
                .await?;
        }
        let mut out = rows
            .iter()
            .map(|r| r.try_get::<String>("data").map(|d| parse_json(&d)))
            .collect::<std::result::Result<Vec<_>, _>>()?;
        out.reverse();
        Ok(out)
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn add_notification(&self, n: &Value) -> Result<()> {
        let q = self
            .db
            .query("INSERT OR REPLACE INTO notifications (id, at, read, data) VALUES (?, ?, ?, ?)")
            .bind(n.get("id").and_then(Value::as_str).unwrap_or_default().to_owned());
        let q = match bind_number(n.get("at").unwrap_or(&Value::Null)) {
            Some(NumberArg::Int(x)) => q.bind(x),
            Some(NumberArg::Float(x)) => q.bind(x),
            None => q.bind(0i64),
        };
        q.bind(i64::from(n.get("read").and_then(Value::as_bool).unwrap_or(false)))
            .bind(n.to_string())
            .statement()
            .await?;
        Ok(())
    }

    /// The latest notifications, newest first, each with whether it was read.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn recent_notifications(&self, limit: i64) -> Result<Vec<Value>> {
        let rows = self
            .db
            .query("SELECT data, read FROM notifications ORDER BY at DESC LIMIT ?")
            .bind(limit)
            .select()
            .await?;
        let mut out = Vec::new();
        for r in rows {
            let mut n = parse_json(&r.try_get::<String>("data")?);
            if let Value::Object(map) = &mut n {
                map.insert("read".into(), Value::from(r.try_get::<i64>("read")? == 1));
            }
            out.push(n);
        }
        Ok(out)
    }

    /// Whether a notification is kept and not read yet.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn notification_unread(&self, id: &str) -> Result<bool> {
        let read: Option<i64> = self
            .db
            .query("SELECT read FROM notifications WHERE id = ?")
            .bind(id.to_owned())
            .scalar()
            .await?;
        Ok(read == Some(0))
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn mark_read(&self, ids: &[String]) -> Result<()> {
        for id in ids {
            self.db
                .query("UPDATE notifications SET read = 1 WHERE id = ?")
                .bind(id.clone())
                .update()
                .await?;
        }
        Ok(())
    }

    // ---- Web Push ----

    /// Keeps a browser's subscription, or changes its kinds; an endpoint taken by another browser moves to it.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn save_push_subscription(&self, s: &PushSubscription, now: i64) -> Result<()> {
        self.db
            .query(
                "INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES (?, ?, ?, ?, ?, ?)
                 ON CONFLICT(endpoint) DO UPDATE SET device_id = excluded.device_id, p256dh = excluded.p256dh,
                   auth = excluded.auth, kinds = excluded.kinds",
            )
            .bind(s.endpoint.clone())
            .bind(s.device_id.clone())
            .bind(s.p256dh.clone())
            .bind(s.auth.clone())
            .bind(serde_json::to_string(&s.kinds).unwrap_or_else(|_| "[]".into()))
            .bind(now)
            .statement()
            .await?;
        Ok(())
    }

    /// A browser's subscriptions, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn push_subscriptions_of(&self, device_id: &str) -> Result<Vec<PushSubscription>> {
        let rows = self
            .db
            .query("SELECT * FROM push_subscriptions WHERE device_id = ? ORDER BY created_at, endpoint")
            .bind(device_id.to_owned())
            .select()
            .await?;
        rows.iter().map(push_subscription).collect()
    }

    /// The subscriptions of the browsers still registered.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn push_subscriptions(&self) -> Result<Vec<PushSubscription>> {
        let rows = self
            .db
            .query(
                "SELECT p.* FROM push_subscriptions p JOIN devices d ON d.id = p.device_id
                 WHERE d.revoked_at IS NULL ORDER BY p.created_at, p.endpoint",
            )
            .select()
            .await?;
        rows.iter().map(push_subscription).collect()
    }

    /// Forgets a subscription; with `device_id`, only that browser's.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn delete_push_subscription(&self, endpoint: &str, device_id: Option<&str>) -> Result<bool> {
        let n = match device_id {
            Some(d) => {
                self.db
                    .query("DELETE FROM push_subscriptions WHERE endpoint = ? AND device_id = ?")
                    .bind(endpoint.to_owned())
                    .bind(d.to_owned())
                    .delete()
                    .await?
            }
            None => {
                self.db
                    .query("DELETE FROM push_subscriptions WHERE endpoint = ?")
                    .bind(endpoint.to_owned())
                    .delete()
                    .await?
            }
        };
        Ok(n > 0)
    }
}

/// A browser's Web Push subscription, as kept.
#[derive(Clone, Debug)]
pub struct PushSubscription {
    pub endpoint: String,
    pub device_id: String,
    pub p256dh: String,
    pub auth: String,
    pub kinds: Vec<String>,
}

fn push_subscription(r: &AnyRow) -> Result<PushSubscription> {
    let kinds: String = r.try_get("kinds")?;
    Ok(PushSubscription {
        endpoint: r.try_get("endpoint")?,
        device_id: r.try_get("device_id")?,
        p256dh: r.try_get("p256dh")?,
        auth: r.try_get("auth")?,
        kinds: serde_json::from_str(&kinds).unwrap_or_default(),
    })
}

impl Store {
    /// Whether a plugin is enabled; `None` for one never changed (enabled).
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn plugin_state(&self, id: &str) -> Result<Option<bool>> {
        let enabled: Option<i64> = self
            .db
            .query("SELECT enabled FROM plugins WHERE id = ?")
            .bind(id.to_owned())
            .scalar()
            .await?;
        Ok(enabled.map(|e| e == 1))
    }

    /// The column machines held where the daemon part ran, when that could be chosen; the daemon part now runs on
    /// every working server, and "all" is written for an older Gasho server that reads it.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn set_plugin_state(&self, id: &str, enabled: bool) -> Result<()> {
        self.db
            .query(
                "INSERT INTO plugins (id, enabled, machines) VALUES (?, ?, '\"all\"')
                 ON CONFLICT(id) DO UPDATE SET enabled = excluded.enabled, machines = excluded.machines",
            )
            .bind(id.to_owned())
            .bind(i64::from(enabled))
            .statement()
            .await?;
        Ok(())
    }

    async fn plugin_values(&self, table: &str, id: &str) -> Result<Map<String, Value>> {
        let rows = self
            .db
            .query(laravel::db::sqlx::AssertSqlSafe(format!(
                "SELECT key, value FROM {table} WHERE plugin = ?"
            )))
            .bind(id.to_owned())
            .select()
            .await?;
        let mut out = Map::new();
        for r in &rows {
            let key: String = r.try_get("key")?;
            let value: String = r.try_get("value")?;
            // One that cannot be read is left out: the default applies.
            if let Ok(v) = serde_json::from_str::<Value>(&value) {
                out.insert(key, v);
            }
        }
        Ok(out)
    }

    /// The settings of a plugin that the Gasho server keeps (scope "server"), as saved.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn plugin_settings(&self, id: &str) -> Result<Map<String, Value>> {
        self.plugin_values("plugin_settings", id).await
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn set_plugin_setting(&self, id: &str, key: &str, value: &Value) -> Result<()> {
        self.set_plugin_value("plugin_settings", id, key, &value.to_string())
            .await
    }

    /// The JSON values a plugin's web part keeps for every browser (useSharedState), as saved.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn plugin_shared(&self, id: &str) -> Result<Map<String, Value>> {
        self.plugin_values("plugin_shared", id).await
    }

    /// Saves a value as JSON text that is already checked (`json`), so that its size is what was counted.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn set_plugin_shared(&self, id: &str, key: &str, json: &str) -> Result<()> {
        self.set_plugin_value("plugin_shared", id, key, json).await
    }

    async fn set_plugin_value(&self, table: &str, id: &str, key: &str, json: &str) -> Result<()> {
        self.db
            .query(laravel::db::sqlx::AssertSqlSafe(format!(
                "INSERT INTO {table} (plugin, key, value) VALUES (?, ?, ?) ON CONFLICT(plugin, key) DO UPDATE SET value = excluded.value"
            )))
            .bind(id.to_owned())
            .bind(key.to_owned())
            .bind(json.to_owned())
            .statement()
            .await?;
        Ok(())
    }

    /// Forgets a removed plugin: its state, its settings and its shared values.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn forget_plugin(&self, id: &str) -> Result<()> {
        self.db
            .query("DELETE FROM plugins WHERE id = ?")
            .bind(id.to_owned())
            .statement()
            .await?;
        self.db
            .query("DELETE FROM plugin_settings WHERE plugin = ?")
            .bind(id.to_owned())
            .statement()
            .await?;
        self.db
            .query("DELETE FROM plugin_shared WHERE plugin = ?")
            .bind(id.to_owned())
            .statement()
            .await?;
        Ok(())
    }
}

/// For the tests and the command line: the time now.
pub fn now() -> i64 {
    now_ms()
}

#[cfg(test)]
mod tests {
    #[test]
    fn days() {
        assert_eq!(super::day_of(0), "1970-01-01");
        assert_eq!(super::day_of(1_796_083_200_000), "2026-12-01");
        assert_eq!(super::day_of(951_782_400_000), "2000-02-29");
    }
}
