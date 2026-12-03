//! The browser's device cookie (`gasho_device=<device id>.<token>`), checked as the TypeScript gasho-hub checks it:
//! the SHA-256 of the token, in hex, against `devices.token_hash`, for a device that is not revoked.
use laravel::auth::{Authenticatable, RequestGuard};
use laravel::hash::PasswordHash;
use laravel::http::Request;
use serde::Serialize;
use sha2::{Digest, Sha256};

#[derive(Clone, Debug, Serialize)]
pub struct Device {
    pub id: String,
    pub kind: String,
    pub name: String,
}

impl Authenticatable for Device {
    type Id = String;

    fn auth_id(&self) -> String {
        self.id.clone()
    }

    fn auth_password(&self) -> Option<&PasswordHash> {
        None
    }

    fn remember_token(&self) -> Option<&str> {
        None
    }
}

/// The value of one cookie, as `parseCookies` of auth.ts reads it (no URI decoding here: ids and tokens need none).
fn cookie<'a>(header: &'a str, name: &str) -> Option<&'a str> {
    header.split(';').find_map(|part| {
        let (key, value) = part.split_once('=')?;
        (key.trim() == name).then(|| value.trim())
    })
}

pub struct DeviceCookie;

impl RequestGuard for DeviceCookie {
    type User = Device;

    async fn user(&self, request: &Request) -> laravel::Result<Option<Device>> {
        let Some(value) = request.header("cookie").and_then(|h| cookie(h, "gasho_device")) else {
            return Ok(None);
        };
        let Some((id, token)) = value.split_once('.').filter(|(id, token)| !id.is_empty() && !token.is_empty()) else {
            return Ok(None);
        };
        let row = laravel::db::default_connection()?
            .query("SELECT id, kind, name, token_hash FROM devices WHERE id = ? AND kind = 'browser' AND revoked_at IS NULL")
            .bind(id.to_owned())
            .select_one()
            .await?;
        let Some(row) = row else { return Ok(None) };
        let stored: String = row.try_get("token_hash")?;
        let given = hex::encode(Sha256::digest(token.as_bytes()));
        // Both are hex of 32 bytes; compared in constant time as sameHash does.
        let same = stored.len() == given.len() && stored.bytes().zip(given.bytes()).fold(0u8, |acc, (a, b)| acc | (a ^ b)) == 0;
        if !same {
            return Ok(None);
        }
        Ok(Some(Device { id: row.try_get("id")?, kind: row.try_get("kind")?, name: row.try_get("name")? }))
    }
}
