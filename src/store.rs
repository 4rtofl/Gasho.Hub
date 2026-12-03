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

const EVENT_TTL_MS: i64 = 7 * 24 * 3600_000;
const NOTIFICATION_TTL_MS: i64 = 30 * 24 * 3600_000;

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
        let device = Device { id, kind, name: name.to_owned(), created_at: now, last_seen_at: None, revoked_at: None };
        Ok((device, token))
    }

    /// The device, if the token is its own and it was not revoked (and, with `kind`, is of that kind).
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn verify_device(&self, id: &str, token: &str, kind: Option<DeviceKind>) -> Result<Option<Device>> {
        let Some(row) = self.db.query("SELECT * FROM devices WHERE id = ?").bind(id.to_owned()).select_one().await? else {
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
        let row = self.db.query("SELECT * FROM devices WHERE id = ?").bind(id.to_owned()).select_one().await?;
        row.as_ref().map(device).transpose()
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn touch_device(&self, id: &str, now: i64) -> Result<()> {
        self.db.query("UPDATE devices SET last_seen_at = ? WHERE id = ?").bind(now).bind(id.to_owned()).update().await?;
        Ok(())
    }

    /// The devices not revoked, oldest first.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn list_devices(&self) -> Result<Vec<Device>> {
        let rows = self.db.query("SELECT * FROM devices WHERE revoked_at IS NULL ORDER BY created_at").select().await?;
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
            let row = self.db.query("SELECT revoked_at FROM devices WHERE id = ?").bind(id.clone()).select_one().await?;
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
        self.db.query("DELETE FROM machines WHERE id = ?").bind(id.to_owned()).delete().await?;
        self.db.query("DELETE FROM token_days WHERE machine = ?").bind(id.to_owned()).delete().await?;
        self.db.query("DELETE FROM worktree_names WHERE machine = ?").bind(id.to_owned()).delete().await?;
        self.db.query("DELETE FROM push_subscriptions WHERE device_id = ?").bind(id.to_owned()).delete().await?;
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
        Ok(self.db.query("SELECT value FROM meta WHERE key = ?").bind(key.to_owned()).scalar().await?)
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
        self.db.query("DELETE FROM events WHERE at < ?").bind(now - EVENT_TTL_MS).delete().await?;
        self.db.query("DELETE FROM notifications WHERE at < ?").bind(now - NOTIFICATION_TTL_MS).delete().await?;
        self.db.query("DELETE FROM pairing_codes WHERE expires_at < ?").bind(now - 24 * 3600_000).delete().await?;
        Ok(())
    }
}

/// For the tests and the command line: the time now.
pub fn now() -> i64 {
    now_ms()
}
