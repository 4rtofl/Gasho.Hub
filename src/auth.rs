//! Secrets for registering devices: pairing codes, device tokens and the browser's cookie (auth.ts of the TypeScript
//! gasho-hub, 4rtofl/Gasho 3cbef57).
use std::collections::HashMap;
use std::sync::Mutex;

use base64::Engine;
use rand::Rng;
use sha2::{Digest, Sha256};
use subtle::ConstantTimeEq;

/// No I, L, O, 0 or 1, which are easy to misread.
const CODE_ALPHABET: &[u8] = b"ABCDEFGHJKMNPQRSTUVWXYZ23456789";
pub const PAIRING_CODE_TTL_MS: i64 = 10 * 60_000;

pub const DEVICE_COOKIE: &str = "gasho_device";
/// The longest lifetime browsers keep.
const COOKIE_MAX_AGE: i64 = 400 * 24 * 3600;

/// 32 random bytes, base64url without padding.
pub fn new_token() -> String {
    let mut bytes = [0u8; 32];
    rand::rng().fill(&mut bytes);
    base64::engine::general_purpose::URL_SAFE_NO_PAD.encode(bytes)
}

/// The SHA-256 of a secret, in hex: what hub.db keeps of tokens and codes.
pub fn hash_secret(secret: &str) -> String {
    hex::encode(Sha256::digest(secret.as_bytes()))
}

/// Two hashes in hex, compared in constant time; empty or malformed ones never match.
pub fn same_hash(a: &str, b: &str) -> bool {
    match (hex::decode(a), hex::decode(b)) {
        (Ok(x), Ok(y)) => !x.is_empty() && x.len() == y.len() && bool::from(x.ct_eq(&y)),
        _ => false,
    }
}

/// "ABCD-EF23": 8 characters from a 31-letter alphabet.
pub fn new_pairing_code() -> String {
    let mut rng = rand::rng();
    let s: String = (0..8)
        .map(|_| CODE_ALPHABET[rng.random_range(0..CODE_ALPHABET.len())] as char)
        .collect();
    format!("{}-{}", &s[..4], &s[4..])
}

/// Takes lower case, spaces and missing hyphens.
pub fn normalize_code(input: &str) -> String {
    // toUpperCase, then only A-Z and 0-9 are kept.
    let s: String = input
        .to_uppercase()
        .chars()
        .filter(|c| c.is_ascii_uppercase() || c.is_ascii_digit())
        .collect();
    if s.len() == 8 {
        format!("{}-{}", &s[..4], &s[4..])
    } else {
        s
    }
}

/// The cookies of a `Cookie` header. A value that is not URI-encoded (set by another app on the same host name) is
/// kept as it is.
pub fn parse_cookies(header: Option<&str>) -> HashMap<String, String> {
    let mut out = HashMap::new();
    let Some(header) = header else { return out };
    for part in header.split(';') {
        let Some(i) = part.find('=') else { continue };
        let key = part[..i].trim();
        if key.is_empty() {
            continue;
        }
        let value = part[i + 1..].trim();
        out.insert(
            key.to_owned(),
            decode_uri_component(value).unwrap_or_else(|| value.to_owned()),
        );
    }
    out
}

/// decodeURIComponent: `None` where it would throw (a bad escape, or bytes that are not UTF-8).
pub fn decode_uri_component(s: &str) -> Option<String> {
    let bytes = s.as_bytes();
    let mut out = Vec::with_capacity(bytes.len());
    let mut i = 0;
    while i < bytes.len() {
        if bytes[i] == b'%' {
            let hex = s.get(i + 1..i + 3)?;
            out.push(u8::from_str_radix(hex, 16).ok()?);
            i += 3;
        } else {
            out.push(bytes[i]);
            i += 1;
        }
    }
    String::from_utf8(out).ok()
}

/// The cookie's value is "<device id>.<token>".
pub fn device_cookie(device_id: &str, token: &str, secure: bool) -> String {
    format!(
        "{DEVICE_COOKIE}={device_id}.{token}; Path=/; HttpOnly; SameSite=Strict; Max-Age={COOKIE_MAX_AGE}{}",
        if secure { "; Secure" } else { "" }
    )
}

pub fn clear_device_cookie() -> String {
    format!("{DEVICE_COOKIE}=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0")
}

/// The device id and token of the browser's cookie.
pub fn parse_device_cookie(header: Option<&str>) -> Option<(String, String)> {
    let value = parse_cookies(header).remove(DEVICE_COOKIE)?;
    let i = value.find('.')?;
    if i == 0 || i == value.len() - 1 {
        return None;
    }
    Some((value[..i].to_owned(), value[i + 1..].to_owned()))
}

/// Counts failures per key in a fixed window; slows down guessing pairing codes.
pub struct RateLimiter {
    limit: u32,
    window_ms: i64,
    hits: Mutex<HashMap<String, (u32, i64)>>,
}

impl RateLimiter {
    pub fn new(limit: u32, window_ms: i64) -> Self {
        Self {
            limit,
            window_ms,
            hits: Mutex::new(HashMap::new()),
        }
    }

    pub fn blocked(&self, key: &str, now: i64) -> bool {
        let hits = self.hits.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
        hits.get(key)
            .is_some_and(|&(count, reset_at)| reset_at > now && count >= self.limit)
    }

    pub fn fail(&self, key: &str, now: i64) {
        let mut hits = self.hits.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
        match hits.get_mut(key) {
            Some((count, reset_at)) if *reset_at > now => *count += 1,
            _ => {
                hits.insert(key.to_owned(), (1, now + self.window_ms));
            }
        }
    }
}

/// Milliseconds since 1970, as Date.now().
pub fn now_ms() -> i64 {
    std::time::SystemTime::now()
        .duration_since(std::time::UNIX_EPOCH)
        .map_or(0, |d| d.as_millis() as i64)
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn codes_avoid_look_alike_characters_and_sloppy_input_is_taken() {
        for _ in 0..50 {
            let code = new_pairing_code();
            assert_eq!(code.len(), 9);
            assert!(!code.contains(['I', 'L', 'O', '0', '1']), "{code}");
            assert_eq!(normalize_code(&code.to_lowercase().replace('-', " ")), code);
        }
        assert_eq!(normalize_code("abc"), "ABC");
    }

    #[test]
    fn cookies() {
        assert_eq!(
            parse_device_cookie(Some("a=1; b = 2; gasho_device=id.tok")),
            Some(("id".into(), "tok".into()))
        );
        assert_eq!(parse_device_cookie(Some("gasho_device=nodot")), None);
        assert_eq!(parse_device_cookie(Some("gasho_device=.x")), None);
        assert_eq!(parse_device_cookie(Some("gasho_device=x.")), None);
        assert_eq!(parse_cookies(Some("other=%E0%A4%A"))["other"], "%E0%A4%A");
        assert_eq!(parse_cookies(Some("x=%41"))["x"], "A");
    }

    #[test]
    fn the_rate_limiter_blocks_after_the_limit_until_the_window_ends() {
        let r = RateLimiter::new(2, 1000);
        r.fail("a", 0);
        assert!(!r.blocked("a", 1));
        r.fail("a", 1);
        assert!(r.blocked("a", 2));
        assert!(!r.blocked("b", 2));
        assert!(!r.blocked("a", 1000));
    }

    /// apps/hub/test/auth.test.ts:31 (4rtofl/Gasho 3cbef57), with the clock given.
    #[test]
    fn rate_limiter_blocks_after_the_limit_within_the_window() {
        let r = RateLimiter::new(3, 1000);
        for _ in 0..3 {
            r.fail("ip", 0);
        }
        assert!(r.blocked("ip", 10));
        assert!(!r.blocked("other", 10));
        assert!(!r.blocked("ip", 1001));
    }

    #[test]
    fn hashes() {
        assert!(same_hash(&hash_secret("x"), &hash_secret("x")));
        assert!(!same_hash(&hash_secret("x"), &hash_secret("y")));
        assert!(!same_hash("", ""));
    }
}
