//! Web Push to the browsers that asked for it (push.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): the VAPID
//! keys (RFC 8292), kept in meta as the TypeScript gasho-hub keeps them (a JWK), the browsers' subscriptions, the
//! encryption of the message (RFC 8291, aes128gcm), and the sending, with Laravel Rust's HTTP client.
use base64::Engine;
use base64::engine::general_purpose::URL_SAFE_NO_PAD;
use p256::SecretKey;
use p256::elliptic_curve::sec1::ToEncodedPoint;
use rand::Rng;
use serde_json::{Value, json};

use crate::store::{PushSubscription, Store};

/// Who sends, as the push services see it (VAPID `sub`): a URL of the project, no personal contact.
pub const DEFAULT_VAPID_SUBJECT: &str = "https://github.com/4rtofl/Gasho";
pub const NOTIFICATION_KINDS: [&str; 4] = ["done", "permission", "idle", "error"];
/// Subscriptions kept per browser: a browser has one per Service Worker, so more are left over ones.
const MAX_PER_DEVICE: usize = 5;
const MAX_ENDPOINT: usize = 1024;
const VAPID_KEY: &str = "vapid";
/// How long a push service keeps a message for a phone that is off (s).
const TTL_S: u32 = 24 * 3600;
const SEND_TIMEOUT_S: i64 = 15;

/// The lock screen's text for each kind (with the session's name as the title).
fn kind_text(kind: &str) -> &'static str {
    match kind {
        "done" => "応答が終わりました",
        "permission" => "確認を待っています",
        "idle" => "入力を待っています",
        _ => "エラーで止まりました",
    }
}

#[derive(Clone)]
pub struct VapidKeys {
    pub secret: SecretKey,
    /// The uncompressed P-256 point (65 bytes), base64url: browsers subscribe with it.
    pub public_key: String,
}

fn public_key_of(secret: &SecretKey) -> String {
    URL_SAFE_NO_PAD.encode(secret.public_key().to_encoded_point(false).as_bytes())
}

fn new_secret() -> SecretKey {
    loop {
        let mut bytes = [0u8; 32];
        rand::rng().fill(&mut bytes);
        if let Ok(key) = SecretKey::from_slice(&bytes) {
            return key;
        }
    }
}

/// The VAPID keys in the database, made and kept the first time. A key that cannot be read is made again: the
/// subscriptions made with the old one stop working, and the browsers subscribe again.
///
/// # Errors
///
/// When the database cannot be read or written.
pub async fn vapid_keys(store: &Store) -> laravel::Result<VapidKeys> {
    if let Some(saved) = store.get_meta(VAPID_KEY).await?
        && let Ok(secret) = SecretKey::from_jwk_str(&saved)
    {
        return Ok(VapidKeys {
            public_key: public_key_of(&secret),
            secret,
        });
    }
    let secret = new_secret();
    store.set_meta(VAPID_KEY, &secret.to_jwk_string()).await?;
    Ok(VapidKeys {
        public_key: public_key_of(&secret),
        secret,
    })
}

/// A subscription a browser sent, checked: (endpoint, p256dh, auth).
pub fn check_subscription(v: &Value) -> Option<(String, String, String)> {
    let endpoint = v.get("endpoint")?.as_str()?;
    if endpoint.len() > MAX_ENDPOINT || !endpoint.starts_with("https://") || endpoint.len() <= "https://".len() {
        return None;
    }
    let keys = v.get("keys")?;
    let p256dh = keys.get("p256dh")?.as_str()?;
    let auth = keys.get("auth")?.as_str()?;
    if p256dh.len() > 200 || auth.len() > 100 {
        return None;
    }
    let point = from_b64url(p256dh);
    if point.len() != 65 || point[0] != 4 || from_b64url(auth).len() != 16 {
        return None;
    }
    Some((endpoint.to_owned(), p256dh.to_owned(), auth.to_owned()))
}

/// base64url as Buffer.from(s, "base64url") reads it: padding and what is not of the alphabet are passed over.
fn from_b64url(s: &str) -> Vec<u8> {
    let clean: String = s
        .chars()
        .filter(|c| c.is_ascii_alphanumeric() || *c == '-' || *c == '_')
        .collect();
    let clean = if clean.len() % 4 == 1 {
        &clean[..clean.len() - 1]
    } else {
        &clean[..]
    };
    URL_SAFE_NO_PAD.decode(clean).unwrap_or_default()
}

pub fn check_kinds(v: &Value) -> Vec<String> {
    let Value::Array(list) = v else { return vec![] };
    NOTIFICATION_KINDS
        .iter()
        .filter(|k| list.iter().any(|x| x.as_str() == Some(k)))
        .map(|k| (*k).to_owned())
        .collect()
}

/// The Authorization header for a push service (RFC 8292): a JWT signed with the VAPID key, and the public key.
pub fn vapid_authorization(endpoint: &str, keys: &VapidKeys, subject: &str, now_ms: i64) -> Result<String, String> {
    use p256::ecdsa::signature::Signer;
    let url = url::Url::parse(endpoint).map_err(|e| e.to_string())?;
    let header = URL_SAFE_NO_PAD.encode(r#"{"typ":"JWT","alg":"ES256"}"#);
    // 12 hours, as the push services accept at most 24.
    let claims = json!({ "aud": url.origin().ascii_serialization(), "exp": now_ms.div_euclid(1000) + 12 * 3600, "sub": subject });
    let body = URL_SAFE_NO_PAD.encode(claims.to_string());
    let key = p256::ecdsa::SigningKey::from(&keys.secret);
    let signature: p256::ecdsa::Signature = key.sign(format!("{header}.{body}").as_bytes());
    Ok(format!(
        "vapid t={header}.{body}.{}, k={}",
        URL_SAFE_NO_PAD.encode(signature.to_bytes()),
        keys.public_key
    ))
}

fn hkdf(salt: &[u8], ikm: &[u8], info: &[u8], len: usize) -> Vec<u8> {
    let mut okm = vec![0u8; len];
    hkdf::Hkdf::<sha2::Sha256>::new(Some(salt), ikm)
        .expand(info, &mut okm)
        .expect("a short key");
    okm
}

/// Encrypts a message for a subscription (RFC 8291, Content-Encoding aes128gcm, one record), with the ephemeral key
/// and salt given (new ones for each message, but for tests).
pub fn encrypt_payload(
    plaintext: &[u8],
    p256dh: &str,
    auth: &str,
    salt: [u8; 16],
    ephemeral: &SecretKey,
) -> Result<Vec<u8>, String> {
    use aes_gcm::aead::{Aead, KeyInit};
    let ua_public = from_b64url(p256dh);
    let auth_secret = from_b64url(auth);
    let ua = p256::PublicKey::from_sec1_bytes(&ua_public).map_err(|e| e.to_string())?;
    let as_public = ephemeral.public_key().to_encoded_point(false);
    let as_public = as_public.as_bytes();
    let shared = p256::ecdh::diffie_hellman(ephemeral.to_nonzero_scalar(), ua.as_affine());
    let key_info = [b"WebPush: info\0".as_slice(), &ua_public, as_public].concat();
    let ikm = hkdf(&auth_secret, shared.raw_secret_bytes(), &key_info, 32);
    let cek = hkdf(&salt, &ikm, b"Content-Encoding: aes128gcm\0", 16);
    let nonce = hkdf(&salt, &ikm, b"Content-Encoding: nonce\0", 12);
    let cipher = aes_gcm::Aes128Gcm::new_from_slice(&cek).map_err(|e| e.to_string())?;
    // The last (and only) record ends with the delimiter 2, without padding.
    let record = [plaintext, &[2]].concat();
    let nonce: [u8; 12] = nonce.try_into().expect("12 bytes");
    let body = cipher
        .encrypt(&nonce.into(), record.as_slice())
        .map_err(|e| e.to_string())?;
    let mut out = Vec::with_capacity(21 + as_public.len() + body.len());
    out.extend_from_slice(&salt);
    out.extend_from_slice(&4096u32.to_be_bytes());
    out.push(u8::try_from(as_public.len()).expect("65"));
    out.extend_from_slice(as_public);
    out.extend_from_slice(&body);
    Ok(out)
}

/// Encrypts a message for a subscription, with a new salt and ephemeral key.
pub fn encrypt_for(plaintext: &[u8], p256dh: &str, auth: &str) -> Result<Vec<u8>, String> {
    let mut salt = [0u8; 16];
    rand::rng().fill(&mut salt);
    encrypt_payload(plaintext, p256dh, auth, salt, &new_secret())
}

/// What a notification says on the lock screen: the session's name and what happened, nothing of the conversation.
/// A plugin's notification says what its title says (written for this, without the body).
pub fn push_payload_of(n: &Value, label: &str, badge: usize) -> Value {
    let s = |k: &str| n.get(k).and_then(Value::as_str).unwrap_or_default();
    let kind = s("kind");
    let body = if n.get("plugin").is_some() {
        s("title")
    } else {
        kind_text(kind)
    };
    let tag = format!("{}/{}", s("machine"), s("sessionId"));
    let url = format!(
        "/#/s/{}/{}",
        crate::js::encode_uri_component(s("machine")),
        crate::js::encode_uri_component(s("sessionId"))
    );
    json!({ "title": label, "body": body, "kind": kind, "tag": tag, "url": url, "badge": badge })
}

/// Keeps the browsers' subscriptions and sends them notifications.
#[derive(Clone)]
pub struct Push {
    store: Store,
    keys: VapidKeys,
    pub subject: String,
    /// The application's context, which the sending runs in (see `in_context`).
    context: Option<laravel::context::Context>,
}

impl Push {
    /// # Errors
    ///
    /// When the keys cannot be read or kept.
    pub async fn new(store: Store, subject: String) -> laravel::Result<Self> {
        let keys = vapid_keys(&store).await?;
        Ok(Self {
            store,
            keys,
            subject,
            context: None,
        })
    }

    /// Sends in the application's `context`: the relay's tasks run outside it.
    #[must_use]
    pub fn in_context(mut self, context: Option<laravel::context::Context>) -> Self {
        self.context = context;
        self
    }

    pub fn keys(&self) -> &VapidKeys {
        &self.keys
    }

    /// What a browser is told: the public key, and its subscriptions.
    ///
    /// # Errors
    ///
    /// When the database cannot be read.
    pub async fn info(&self, device_id: &str) -> laravel::Result<Value> {
        let subs = self.store.push_subscriptions_of(device_id).await?;
        let subscriptions: Vec<Value> = subs
            .iter()
            .map(|s| json!({ "endpoint": s.endpoint, "kinds": s.kinds }))
            .collect();
        Ok(json!({ "publicKey": self.keys.public_key, "subscriptions": subscriptions }))
    }

    /// Keeps a browser's subscription (false when it is not one), and only its newest few.
    ///
    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn subscribe(&self, device_id: &str, subscription: &Value, kinds: &Value) -> laravel::Result<bool> {
        let Some((endpoint, p256dh, auth)) = check_subscription(subscription) else {
            return Ok(false);
        };
        let sub = PushSubscription {
            endpoint: endpoint.clone(),
            device_id: device_id.to_owned(),
            p256dh,
            auth,
            kinds: check_kinds(kinds),
        };
        self.store.save_push_subscription(&sub, crate::auth::now_ms()).await?;
        let all = self.store.push_subscriptions_of(device_id).await?;
        let extra = all.len().saturating_sub(MAX_PER_DEVICE);
        for old in &all[..extra] {
            if old.endpoint != endpoint {
                self.store.delete_push_subscription(&old.endpoint, None).await?;
            }
        }
        Ok(true)
    }

    /// Sends a notification to every subscription that asked for its kind, but not to the browsers in `on_screen` (one
    /// of their pages is on screen). A subscription the push service no longer knows (404, 410) is forgotten.
    pub async fn notify(&self, n: &Value, label: &str, badge: usize, on_screen: &[String]) {
        let kind = n.get("kind").and_then(Value::as_str).unwrap_or_default();
        let subs = match self.store.push_subscriptions().await {
            Ok(subs) => subs,
            Err(e) => return crate::serve::log(&format!("web push: cannot read the subscriptions: {e}")),
        };
        let subs: Vec<PushSubscription> = subs
            .into_iter()
            .filter(|s| s.kinds.iter().any(|k| k == kind) && !on_screen.contains(&s.device_id))
            .collect();
        if subs.is_empty() {
            return;
        }
        let payload = push_payload_of(n, label, badge).to_string();
        futures_util::future::join_all(subs.iter().map(|s| self.send_to(s, payload.as_bytes()))).await;
    }

    async fn send_to(&self, s: &PushSubscription, payload: &[u8]) {
        use laravel::time::ToSpan;
        let host = url::Url::parse(&s.endpoint).ok().map_or_else(
            || s.endpoint.clone(),
            |u| {
                u.host_str()
                    .map(|h| u.port().map_or_else(|| h.to_owned(), |p| format!("{h}:{p}")))
                    .unwrap_or_default()
            },
        );
        let prepared = vapid_authorization(&s.endpoint, &self.keys, &self.subject, crate::auth::now_ms())
            .and_then(|authorization| Ok((authorization, encrypt_for(payload, &s.p256dh, &s.auth)?)));
        let (authorization, body) = match prepared {
            Ok(p) => p,
            Err(e) => return crate::serve::log(&format!("web push: could not send to {host}: {e}")),
        };
        let post = laravel::http::client::post(s.endpoint.clone())
            .header("authorization", authorization)
            .header("content-encoding", "aes128gcm")
            .header("ttl", TTL_S.to_string())
            .header("urgency", "high")
            .body(body, "application/octet-stream")
            .timeout(SEND_TIMEOUT_S.seconds())
            .send();
        // Laravel Rust's HTTP client is used inside the application.
        let sent = match &self.context {
            Some(context) => context.clone().scope(post).await,
            None => post.await,
        };
        match sent {
            Ok(res) => {
                let status = res.status().as_u16();
                if status == 404 || status == 410 {
                    if let Err(e) = self.store.delete_push_subscription(&s.endpoint, None).await {
                        crate::serve::log(&format!("web push: cannot forget a subscription: {e}"));
                    }
                    crate::serve::log(&format!(
                        "web push: {host} no longer knows a subscription ({status}); forgot it"
                    ));
                } else if !(200..300).contains(&status) {
                    crate::serve::log(&format!(
                        "web push: {host} answered {status} {}",
                        crate::js::js_slice(&res.text(), 200)
                    ));
                }
            }
            Err(e) => crate::serve::log(&format!("web push: could not send to {host}: {e}")),
        }
    }

    /// # Errors
    ///
    /// When the database cannot be written.
    pub async fn unsubscribe(&self, device_id: &str, endpoint: &Value) -> laravel::Result<()> {
        if let Some(endpoint) = endpoint.as_str() {
            self.store.delete_push_subscription(endpoint, Some(device_id)).await?;
        }
        Ok(())
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    /// The example of RFC 8291 (section 5): the same keys and salt give the same message.
    #[test]
    fn the_example_of_rfc_8291() {
        let ephemeral = SecretKey::from_slice(&from_b64url("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw")).unwrap();
        let salt: [u8; 16] = from_b64url("DGv6ra1nlYgDCS1FRnbzlw").try_into().unwrap();
        let body = encrypt_payload(
            b"When I grow up, I want to be a watermelon",
            "BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
            "BTBZMqHH6r4Tts7J_aSIgg",
            salt,
            &ephemeral,
        )
        .unwrap();
        assert_eq!(
            URL_SAFE_NO_PAD.encode(body),
            "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
        );
    }

    #[test]
    fn a_vapid_token_is_signed_for_the_origin() {
        use p256::ecdsa::signature::Verifier;
        let keys = VapidKeys {
            public_key: public_key_of(&new_secret()),
            secret: new_secret(),
        };
        let keys = VapidKeys {
            public_key: public_key_of(&keys.secret),
            ..keys
        };
        let a = vapid_authorization(
            "https://fcm.googleapis.com:443/fcm/send/x",
            &keys,
            DEFAULT_VAPID_SUBJECT,
            1_000_000,
        )
        .unwrap();
        let (t, k) = a.strip_prefix("vapid t=").unwrap().split_once(", k=").unwrap();
        assert_eq!(k, keys.public_key);
        let parts: Vec<&str> = t.split('.').collect();
        let claims: Value = serde_json::from_slice(&from_b64url(parts[1])).unwrap();
        assert_eq!(
            claims,
            json!({ "aud": "https://fcm.googleapis.com", "exp": 1000 + 12 * 3600, "sub": DEFAULT_VAPID_SUBJECT })
        );
        let signature = p256::ecdsa::Signature::from_slice(&from_b64url(parts[2])).unwrap();
        let verifying = p256::ecdsa::VerifyingKey::from(keys.secret.public_key());
        verifying
            .verify(format!("{}.{}", parts[0], parts[1]).as_bytes(), &signature)
            .unwrap();
    }

    #[test]
    fn the_lock_screen_says_no_more_than_what_happened() {
        let n = json!({ "kind": "permission", "machine": "m 1", "sessionId": "s/1", "title": "x が権限の確認を待っています" });
        assert_eq!(
            push_payload_of(&n, "Bobert", 2),
            json!({ "title": "Bobert", "body": "確認を待っています", "kind": "permission", "tag": "m 1/s/1", "url": "/#/s/m%201/s%2F1", "badge": 2 })
        );
    }

    #[test]
    fn a_jwk_of_node_is_read() {
        // As node:crypto exports a P-256 private key.
        let secret = new_secret();
        let jwk: Value = serde_json::from_str(&secret.to_jwk_string()).unwrap();
        let node = json!({ "kty": "EC", "x": jwk["x"], "y": jwk["y"], "crv": "P-256", "d": jwk["d"] });
        let read = SecretKey::from_jwk_str(&node.to_string()).unwrap();
        assert_eq!(public_key_of(&read), public_key_of(&secret));
        assert_eq!(from_b64url(&public_key_of(&secret)).len(), 65);
    }

    #[test]
    fn subscriptions_are_checked() {
        let p256dh = public_key_of(&new_secret());
        let auth = URL_SAFE_NO_PAD.encode([1u8; 16]);
        let ok = json!({ "endpoint": "https://push.example/x", "keys": { "p256dh": p256dh, "auth": auth } });
        assert!(check_subscription(&ok).is_some());
        let http = json!({ "endpoint": "http://push.example/x", "keys": { "p256dh": p256dh, "auth": auth } });
        assert!(check_subscription(&http).is_none());
        assert_eq!(check_kinds(&json!(["idle", "done", "x"])), vec!["done", "idle"]);
    }

    /// Decrypts an aes128gcm message as the browser does (RFC 8291), with its key and secret.
    fn decrypt(body: &[u8], ua: &SecretKey, auth: &[u8]) -> Vec<u8> {
        use aes_gcm::aead::{Aead, KeyInit};
        let salt = &body[..16];
        let rs = u32::from_be_bytes(body[16..20].try_into().unwrap());
        let idlen = usize::from(body[20]);
        let as_public = &body[21..21 + idlen];
        let data = &body[21 + idlen..];
        assert_eq!(rs, 4096);
        assert!(data.len() <= 4096);
        let as_key = p256::PublicKey::from_sec1_bytes(as_public).unwrap();
        let shared = p256::ecdh::diffie_hellman(ua.to_nonzero_scalar(), as_key.as_affine());
        let ua_public = ua.public_key().to_encoded_point(false);
        let info = [b"WebPush: info\0".as_slice(), ua_public.as_bytes(), as_public].concat();
        let ikm = hkdf(auth, shared.raw_secret_bytes(), &info, 32);
        let cek = hkdf(salt, &ikm, b"Content-Encoding: aes128gcm\0", 16);
        let nonce: [u8; 12] = hkdf(salt, &ikm, b"Content-Encoding: nonce\0", 12).try_into().unwrap();
        let plain = aes_gcm::Aes128Gcm::new_from_slice(&cek)
            .unwrap()
            .decrypt(&nonce.into(), data)
            .unwrap();
        assert_eq!(plain.last(), Some(&2), "the last record's delimiter");
        plain[..plain.len() - 1].to_vec()
    }

    /// apps/hub/test/push.test.ts:82 (4rtofl/Gasho 3cbef57).
    #[test]
    fn the_encryption_is_what_a_browser_decrypts() {
        let ua = new_secret();
        let mut auth = [0u8; 16];
        rand::rng().fill(&mut auth);
        let (p256dh, auth_b64) = (public_key_of(&ua), URL_SAFE_NO_PAD.encode(auth));
        let text = serde_json::to_vec(&json!({ "title": "こんにちは" })).unwrap();
        let body = encrypt_for(&text, &p256dh, &auth_b64).unwrap();
        assert_eq!(decrypt(&body, &ua, &auth), text);
        // A new salt and key each time.
        let again = encrypt_for(&text, &p256dh, &auth_b64).unwrap();
        assert_ne!(again[..86], body[..86]);
    }

    /// apps/hub/test/push.test.ts:91 (4rtofl/Gasho 3cbef57), with the clock given; that the keys are made once and
    /// kept is tests/units.rs's (it needs hub.db).
    #[test]
    fn the_vapid_header_is_a_jwt_for_the_push_services_origin_signed_with_the_key_browsers_subscribe_with() {
        use p256::ecdsa::signature::Verifier;
        let secret = new_secret();
        let keys = VapidKeys {
            public_key: public_key_of(&secret),
            secret,
        };
        // Date.UTC(2026, 10, 16)
        let now = 1_794_787_200_000;
        let h = vapid_authorization("https://web.push.apple.com/QGxx/abc", &keys, DEFAULT_VAPID_SUBJECT, now).unwrap();
        let (t, k) = h.strip_prefix("vapid t=").unwrap().split_once(", k=").unwrap();
        assert_eq!(k, keys.public_key);
        let parts: Vec<&str> = t.split('.').collect();
        assert_eq!(parts.len(), 3);
        let part = |i: usize| serde_json::from_slice::<Value>(&from_b64url(parts[i])).unwrap();
        assert_eq!(part(0), json!({ "typ": "JWT", "alg": "ES256" }));
        assert_eq!(
            part(1),
            json!({ "aud": "https://web.push.apple.com", "exp": now / 1000 + 12 * 3600, "sub": "https://github.com/4rtofl/Gasho" })
        );
        let raw = from_b64url(k);
        assert_eq!(raw.len(), 65);
        let verifying = p256::ecdsa::VerifyingKey::from_sec1_bytes(&raw).unwrap();
        let signature = p256::ecdsa::Signature::from_slice(&from_b64url(parts[2])).unwrap();
        verifying
            .verify(format!("{}.{}", parts[0], parts[1]).as_bytes(), &signature)
            .unwrap();
    }

    /// apps/hub/test/push.test.ts:354 (4rtofl/Gasho 3cbef57).
    #[test]
    fn the_lock_screen_shows_a_plugins_title_and_gashos_fixed_words_for_the_others() {
        let n = json!({ "id": "1", "machine": "m", "sessionId": "s", "at": 1, "kind": "done", "title": "s の応答が終わりました", "body": "会話の中身", "read": false });
        assert_eq!(push_payload_of(&n, "s", 0)["body"], json!("応答が終わりました"));
        let mut with_plugin = n.clone();
        with_plugin["title"] = json!("#5 のレビューが終わりました");
        with_plugin["plugin"] = json!("github-review");
        let said = push_payload_of(&with_plugin, "s", 0);
        assert_eq!(said["body"], json!("#5 のレビューが終わりました"));
        assert_eq!(said["kind"], json!("done"));
    }
}
