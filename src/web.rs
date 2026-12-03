//! What gasho-hub serves over HTTP (server.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57):
//!
//! - `/api/*`: registering and managing devices (JSON), as Laravel Rust routes;
//! - `/plugins/*`: the installed plugins' files, to registered browsers;
//! - `/media/*`: images and videos Claude sent in a session, read from its working server, to registered browsers;
//! - any other path: the files of the screen.
//!
//! Every request must come from an allowed address (netallow.rs); serve.rs checks that before any of these.
use std::net::{IpAddr, SocketAddr};
use std::path::{Component, Path, PathBuf};
use std::sync::{Arc, OnceLock};

use axum::body::Body;
use axum::extract::ConnectInfo;
use axum::http::{HeaderMap, HeaderValue, Method, Response, StatusCode, header};
// The routes take the request as axum gives it, not Laravel Rust's `Request`: that one reads a JSON body before the
// route runs and answers one it cannot read itself (400 `{"message": "Invalid JSON body: …"}`), where the TypeScript
// gasho-hub answers `{"error": "invalid JSON"}` (and 413 past 64 KB); each route reads its body itself.
use axum::extract::Request;
use laravel::prelude::Router as Routes;
use serde::Serialize;
use serde_json::Value;
use tokio::sync::broadcast;

use crate::auth::{RateLimiter, clear_device_cookie, decode_uri_component, device_cookie, now_ms, parse_device_cookie};
use crate::netallow::{self, AllowList};
use crate::store::{Device, DeviceKind, Store};

const MAX_NAME: usize = 60;
const MAX_BODY: usize = 64 * 1024;

/// What changed of the devices, for the relay to act on (close a revoked device's connections, rename a machine).
#[derive(Clone, Debug)]
pub enum DeviceChange {
    Revoked(String),
    Renamed { id: String, name: String },
}

/// What the routes share.
pub struct Web {
    pub store: Store,
    pub allow: AllowList,
    pub web_dist: PathBuf,
    pair_limiter: RateLimiter,
    pub devices: broadcast::Sender<DeviceChange>,
}

impl Web {
    pub fn new(store: Store, allow: AllowList, web_dist: PathBuf) -> Arc<Self> {
        Arc::new(Self {
            store,
            allow,
            web_dist,
            pair_limiter: RateLimiter::new(10, 10 * 60_000),
            devices: broadcast::channel(256).0,
        })
    }

    /// The browser of the request's cookie, if it is registered.
    pub async fn browser(&self, headers: &HeaderMap) -> laravel::Result<Option<Device>> {
        let cookie = headers.get(header::COOKIE).and_then(|v| v.to_str().ok());
        let Some((id, token)) = parse_device_cookie(cookie) else {
            return Ok(None);
        };
        self.store.verify_device(&id, &token, Some(DeviceKind::Browser)).await
    }

    /// Revokes a device, and has the relay close its connections.
    pub async fn revoke_device(&self, id: &str) -> laravel::Result<bool> {
        if !self.store.revoke_device(id, now_ms()).await? {
            return Ok(false);
        }
        let _ = self.devices.send(DeviceChange::Revoked(id.to_owned()));
        Ok(true)
    }

    pub async fn rename_device(&self, id: &str, name: &str) -> laravel::Result<bool> {
        if !self.store.rename_device(id, name).await? {
            return Ok(false);
        }
        let _ = self.devices.send(DeviceChange::Renamed {
            id: id.to_owned(),
            name: name.to_owned(),
        });
        Ok(true)
    }
}

static WEB: OnceLock<Arc<Web>> = OnceLock::new();

/// Sets what the files (outside Laravel Rust) share; once, as gasho-hub starts. It is the application's own `Web`
/// (app.rs `serving`), which the routes of the API resolve from the application instead.
pub fn install(web: Arc<Web>) {
    let _ = WEB.set(web);
}

fn web() -> &'static Arc<Web> {
    WEB.get().expect("web::install runs before the files are served")
}

/// What the routes of the API share: the application's `Web` (app.rs `serving`).
async fn api_web() -> Result<Arc<Web>, HttpError> {
    Ok(Arc::clone(&*laravel::resolve::<Arc<Web>>().await?))
}

// ---- answers ----

/// An error of the API, answered as `{"error": message}`.
struct HttpError(u16, String);

fn err(status: u16, message: &str) -> HttpError {
    HttpError(status, message.to_owned())
}

impl From<laravel::Error> for HttpError {
    fn from(e: laravel::Error) -> Self {
        crate::serve::log(&format!("api error {e}"));
        err(500, "internal error")
    }
}

type ApiResult = std::result::Result<Response<Body>, HttpError>;

fn json(status: u16, body: &impl Serialize, headers: &[(header::HeaderName, String)]) -> Response<Body> {
    let mut res = Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, "application/json; charset=utf-8")
        .header(header::CACHE_CONTROL, "no-store");
    for (k, v) in headers {
        res = res.header(k, v);
    }
    res.body(Body::from(serde_json::to_vec(body).unwrap_or_default()))
        .unwrap_or_default()
}

pub fn text(status: u16, body: &'static str) -> Response<Body> {
    Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, "text/plain; charset=utf-8")
        .body(Body::from(body))
        .unwrap_or_default()
}

fn answer(result: ApiResult) -> Response<Body> {
    result.unwrap_or_else(|HttpError(status, message)| json(status, &serde_json::json!({ "error": message }), &[]))
}

#[derive(Serialize)]
struct Done {
    ok: bool,
}
const OK: Done = Done { ok: true };

// ---- what a request says ----

struct Req {
    method: Method,
    headers: HeaderMap,
    peer: Option<IpAddr>,
}

/// The request, and its body apart (a body is not shared between tasks, the rest is).
fn req(request: Request) -> (Req, Body) {
    let peer = request
        .extensions()
        .get::<ConnectInfo<SocketAddr>>()
        .map(|c| netallow::normalize(c.0.ip()));
    let (parts, body) = request.into_parts();
    (
        Req {
            method: parts.method,
            headers: parts.headers,
            peer,
        },
        body,
    )
}

impl Req {
    fn header(&self, name: header::HeaderName) -> Option<&str> {
        self.headers.get(name).and_then(|v| v.to_str().ok())
    }

    /// Blocks requests from other sites: a change must be JSON (which forms cannot send), from the same origin.
    fn check_same_origin(&self) -> Result<(), HttpError> {
        if let Some(origin) = self.header(header::ORIGIN) {
            let host = url_host(origin).ok_or_else(|| err(403, "bad origin"))?;
            if Some(host.as_str()) != self.header(header::HOST) {
                return Err(err(403, "cross-origin request"));
            }
        }
        if self.method != Method::GET
            && !self
                .header(header::CONTENT_TYPE)
                .unwrap_or("")
                .starts_with("application/json")
        {
            return Err(err(415, "send application/json"));
        }
        Ok(())
    }
}

/// The body as JSON: `{}` when empty.
async fn read_json(body: Body) -> Result<Value, HttpError> {
    {
        let bytes = axum::body::to_bytes(body, MAX_BODY)
            .await
            .map_err(|_| err(413, "request too large"))?;
        if bytes.is_empty() {
            return Ok(Value::Object(serde_json::Map::new()));
        }
        serde_json::from_slice(&bytes).map_err(|_| err(400, "invalid JSON"))
    }
}

impl Req {
    fn https(&self) -> bool {
        self.header(header::HeaderName::from_static("x-forwarded-proto")) == Some("https")
    }

    async fn browser(&self) -> Result<Device, HttpError> {
        api_web()
            .await?
            .browser(&self.headers)
            .await?
            .ok_or_else(|| err(401, "this browser is not registered"))
    }
}

/// The host (and port, unless it is the scheme's own) of an origin, as `new URL(origin).host`.
pub(crate) fn url_host(origin: &str) -> Option<String> {
    let (scheme, rest) = origin.split_once("://")?;
    let scheme = scheme.to_ascii_lowercase();
    if scheme.is_empty() || !scheme.chars().all(|c| c.is_ascii_alphanumeric() || "+-.".contains(c)) {
        return None;
    }
    let authority = rest.split(['/', '?', '#']).next().unwrap_or("");
    let authority = authority
        .rsplit_once('@')
        .map_or(authority, |(_, h)| h)
        .to_ascii_lowercase();
    if authority.is_empty() {
        return None;
    }
    let default = match scheme.as_str() {
        "http" | "ws" => Some(":80"),
        "https" | "wss" => Some(":443"),
        _ => None,
    };
    Some(match default {
        Some(port) if authority.ends_with(port) && !authority.ends_with("]") => {
            authority[..authority.len() - port.len()].to_owned()
        }
        _ => authority,
    })
}

/// A device's name: trimmed, its runs of white space made one space, 1 to 60 characters.
fn clean_name(v: Option<&Value>) -> Result<String, HttpError> {
    let name = match v {
        Some(Value::String(s)) => s.split_whitespace().collect::<Vec<_>>().join(" "),
        _ => String::new(),
    };
    // Counted as JavaScript counts a string's length.
    let len = name.encode_utf16().count();
    if len == 0 || len > MAX_NAME {
        return Err(err(400, &format!("name must be 1-{MAX_NAME} characters")));
    }
    Ok(name)
}

/// A property of the body as JavaScript reads it: `null` has none to read (a TypeError, answered with 500).
fn field<'a>(body: &'a Value, key: &str) -> Result<Option<&'a Value>, HttpError> {
    match body {
        Value::Null => Err(err(500, "internal error")),
        Value::Object(map) => Ok(map.get(key)),
        _ => Ok(None),
    }
}

// ---- the API ----

/// The routes of the API (`/api/...`). Each answers its own method only; any other is "not found", as before.
pub fn api(route: &mut Routes) {
    route.any("/health", health);
    route.any("/pair", pair);
    route.any("/me", me);
    route.any("/logout", logout);
    route.any("/devices", devices);
    route.any("/pairing-codes", pairing_codes);
    route.any("/devices/{id}", device);
    route.fallback(not_found);
}

async fn not_found() -> Response<Body> {
    answer(Err(err(404, "not found")))
}

/// The version too: an update checks that the new version answers.
async fn health(request: Request) -> Response<Body> {
    if request.method() != Method::GET {
        return not_found().await;
    }
    json(200, &serde_json::json!({ "ok": true, "version": crate::VERSION }), &[])
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Paired {
    device_id: String,
    name: String,
    #[serde(skip_serializing_if = "Option::is_none")]
    token: Option<String>,
}

async fn pair(request: Request) -> Response<Body> {
    let (r, body) = req(request);
    if r.method != Method::POST {
        return not_found().await;
    }
    answer(
        async {
            r.check_same_origin()?;
            let w = api_web().await?;
            let ip = r.peer.map_or_else(|| "unknown".to_owned(), |ip| ip.to_string());
            if w.pair_limiter.blocked(&ip, now_ms()) {
                return Err(err(429, "too many attempts; wait a few minutes"));
            }
            let https = r.https();
            let body = read_json(body).await?;
            let kind = field(&body, "kind")?
                .and_then(Value::as_str)
                .and_then(DeviceKind::parse)
                .ok_or_else(|| err(400, "kind must be browser or machine"))?;
            let name = clean_name(field(&body, "name")?)?;
            let consumed = match field(&body, "code")? {
                Some(Value::String(code)) => w.store.consume_pairing_code(code, now_ms()).await?,
                _ => false,
            };
            if !consumed {
                w.pair_limiter.fail(&ip, now_ms());
                return Err(err(400, "the code is wrong, used or expired"));
            }
            let (device, token) = w.store.create_device(kind, &name, now_ms()).await?;
            if kind == DeviceKind::Machine {
                return Ok(json(
                    201,
                    &Paired {
                        device_id: device.id,
                        name: device.name,
                        token: Some(token),
                    },
                    &[],
                ));
            }
            let cookie = device_cookie(&device.id, &token, https);
            Ok(json(
                201,
                &Paired {
                    device_id: device.id,
                    name: device.name,
                    token: None,
                },
                &[(header::SET_COOKIE, cookie)],
            ))
        }
        .await,
    )
}

#[derive(Serialize)]
#[serde(rename_all = "camelCase")]
struct Me {
    id: String,
    kind: DeviceKind,
    name: String,
    created_at: i64,
    current: bool,
}

async fn me(request: Request) -> Response<Body> {
    let (r, _) = req(request);
    if r.method != Method::GET {
        return not_found().await;
    }
    answer(
        async {
            let d = r.browser().await?;
            Ok(json(
                200,
                &Me {
                    id: d.id,
                    kind: d.kind,
                    name: d.name,
                    created_at: d.created_at,
                    current: true,
                },
                &[],
            ))
        }
        .await,
    )
}

async fn logout(request: Request) -> Response<Body> {
    let (r, _) = req(request);
    if r.method != Method::POST {
        return not_found().await;
    }
    answer(
        async {
            r.check_same_origin()?;
            let d = r.browser().await?;
            api_web().await?.revoke_device(&d.id).await?;
            Ok(json(200, &OK, &[(header::SET_COOKIE, clear_device_cookie())]))
        }
        .await,
    )
}

#[derive(Serialize)]
struct Listed {
    #[serde(flatten)]
    device: Device,
    current: bool,
}

async fn devices(request: Request) -> Response<Body> {
    let (r, _) = req(request);
    if r.method != Method::GET {
        return not_found().await;
    }
    answer(
        async {
            let me = r.browser().await?;
            let list: Vec<Listed> = api_web()
                .await?
                .store
                .list_devices()
                .await?
                .into_iter()
                .map(|d| Listed {
                    current: d.id == me.id,
                    device: d,
                })
                .collect();
            Ok(json(200, &list, &[]))
        }
        .await,
    )
}

async fn pairing_codes(request: Request) -> Response<Body> {
    let (r, _) = req(request);
    if r.method != Method::POST {
        return not_found().await;
    }
    answer(
        async {
            r.check_same_origin()?;
            let d = r.browser().await?;
            let code = api_web()
                .await?
                .store
                .create_pairing_code(&format!("device:{}", d.id), now_ms())
                .await?;
            Ok(json(201, &code, &[]))
        }
        .await,
    )
}

/// A device id as the TypeScript gasho-hub's route takes it: 36 of 0-9, a-f and "-".
fn is_device_id(id: &str) -> bool {
    id.len() == 36
        && id
            .bytes()
            .all(|b| b.is_ascii_digit() || (b'a'..=b'f').contains(&b) || b == b'-')
}

async fn device(request: Request) -> Response<Body> {
    let path = request.uri().path().to_owned();
    let (r, body) = req(request);
    let id = path.strip_prefix("/api/devices/").unwrap_or("").to_owned();
    if !is_device_id(&id) || !(r.method == Method::PATCH || r.method == Method::DELETE) {
        return not_found().await;
    }
    answer(
        async {
            r.check_same_origin()?;
            let me = r.browser().await?;
            let w = api_web().await?;
            if r.method == Method::DELETE {
                if !w.revoke_device(&id).await? {
                    return Err(err(404, "no such device"));
                }
                let headers = if id == me.id {
                    vec![(header::SET_COOKIE, clear_device_cookie())]
                } else {
                    vec![]
                };
                return Ok(json(200, &OK, &headers));
            }
            let body = read_json(body).await?;
            let name = clean_name(field(&body, "name")?)?;
            if !w.rename_device(&id, &name).await? {
                return Err(err(404, "no such device"));
            }
            Ok(json(200, &OK, &[]))
        }
        .await,
    )
}

// ---- files ----

fn mime(ext: &str) -> &'static str {
    match ext {
        "html" => "text/html; charset=utf-8",
        "js" | "mjs" => "text/javascript; charset=utf-8",
        "css" => "text/css; charset=utf-8",
        "json" | "map" => "application/json",
        "svg" => "image/svg+xml",
        "png" => "image/png",
        "ico" => "image/x-icon",
        "webmanifest" => "application/manifest+json",
        "woff2" => "font/woff2",
        "txt" => "text/plain; charset=utf-8",
        "jpg" => "image/jpeg",
        "webp" => "image/webp",
        "mp3" => "audio/mpeg",
        _ => "application/octet-stream",
    }
}

fn mime_of(file: &Path) -> &'static str {
    mime(file.extension().and_then(|e| e.to_str()).unwrap_or(""))
}

/// Sends a file. One that cannot be opened (removed since it was found, as by an update) is answered with 500.
async fn send_file(file: &Path, headers: &[(header::HeaderName, &str)]) -> Response<Body> {
    let opened = match tokio::fs::File::open(file).await {
        Ok(f) => f,
        Err(e) => {
            crate::serve::log(&format!("cannot read {}: {e}", file.display()));
            return text(500, "internal error");
        }
    };
    let mut res = Response::builder().status(StatusCode::OK);
    for (k, v) in headers {
        res = res.header(k, HeaderValue::from_str(v).unwrap_or(HeaderValue::from_static("")));
    }
    let stream = tokio_util_stream(opened);
    res.body(stream).unwrap_or_default()
}

fn tokio_util_stream(file: tokio::fs::File) -> Body {
    use futures_util::stream;
    use tokio::io::AsyncReadExt;
    let s = stream::unfold(Some(file), |file| async move {
        let mut file = file?;
        let mut buf = vec![0u8; 64 * 1024];
        match file.read(&mut buf).await {
            Ok(0) => None,
            Ok(n) => {
                buf.truncate(n);
                Some((Ok::<_, std::io::Error>(axum::body::Bytes::from(buf)), Some(file)))
            }
            Err(e) => Some((Err(e), None)),
        }
    });
    Body::from_stream(s)
}

/// `path.resolve(base, rel)` without touching the disk: `..` and `.` taken away.
fn resolve(base: &Path, rel: &str) -> PathBuf {
    let mut out = PathBuf::new();
    for c in base.join(rel).components() {
        match c {
            Component::ParentDir => {
                out.pop();
            }
            Component::CurDir => {}
            other => out.push(other),
        }
    }
    out
}

/// The files of the screen; a path the screen routes itself gets index.html.
async fn serve_static(web_dist: &Path, pathname: &str) -> Response<Body> {
    let Some(decoded) = decode_uri_component(pathname) else {
        return text(400, "bad request");
    };
    let rel = decoded.trim_start_matches('/');
    let root = resolve(web_dist, "");
    let mut file = resolve(web_dist, rel);
    if !file.to_string_lossy().starts_with(&*root.to_string_lossy()) {
        return Response::builder().status(403).body(Body::empty()).unwrap_or_default();
    }
    if rel.is_empty() || !file.exists() || file.is_dir() {
        file = web_dist.join("index.html");
    }
    if !file.exists() {
        return text(503, "gasho-web is not built yet (npm run web:build)");
    }
    // Vite puts a hash in the name of each file it writes to assets/; the others keep their names, so the browser
    // asks whether they changed. The Service Worker (Web Push) is never kept, so an update of the screen reaches it.
    let served = file.strip_prefix(&root).map(Path::to_path_buf).unwrap_or_default();
    let hashed = served.starts_with("assets");
    let worker = served == Path::new("sw.js");
    let cache = if worker {
        "no-store"
    } else if hashed {
        "public, max-age=31536000, immutable"
    } else {
        "no-cache"
    };
    send_file(
        &file,
        &[(header::CONTENT_TYPE, mime_of(&file)), (header::CACHE_CONTROL, cache)],
    )
    .await
}

/// Any path but `/api/`: the plugins' files, the media of sessions, and the screen.
pub async fn files(request: axum::extract::Request) -> Response<Body> {
    let w = web();
    let pathname = request.uri().path().to_owned();
    if pathname.starts_with("/plugins/") || pathname.starts_with("/media/") {
        match w.browser(request.headers()).await {
            Ok(Some(_)) => {}
            Ok(None) => return text(401, "this browser is not registered"),
            Err(e) => {
                crate::serve::log(&format!("cannot check the cookie: {e}"));
                return text(500, "internal error");
            }
        }
        if pathname.starts_with("/media/") {
            return crate::media::serve(request).await;
        }
        // A plugin's files: /plugins/<id>/<hash>/<file>. The hash is the version, so a file never changes under its
        // URL.
        let parts: Option<Vec<String>> = pathname["/plugins/".len()..]
            .split('/')
            .map(crate::auth::decode_uri_component)
            .collect();
        let file = parts.and_then(|p| {
            let (id, hash) = (
                p.first().cloned().unwrap_or_default(),
                p.get(1).cloned().unwrap_or_default(),
            );
            let rest = p.get(2..).map(|r| r.join("/")).unwrap_or_default();
            crate::plugins::registry()?.file_path(&id, &hash, &rest)
        });
        let Some(file) = file else {
            return text(404, "not found");
        };
        let mime = mime_of(&file);
        return send_file(
            &file,
            &[
                (header::CONTENT_TYPE, mime),
                (header::CACHE_CONTROL, "private, max-age=31536000, immutable"),
                (header::X_CONTENT_TYPE_OPTIONS, "nosniff"),
            ],
        )
        .await;
    }
    serve_static(&w.web_dist, &pathname).await
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn origins() {
        assert_eq!(url_host("http://evil.example").as_deref(), Some("evil.example"));
        assert_eq!(url_host("http://127.0.0.1:7740").as_deref(), Some("127.0.0.1:7740"));
        assert_eq!(url_host("https://Host:443/x").as_deref(), Some("host"));
        assert_eq!(url_host("nonsense"), None);
    }

    #[test]
    fn names() {
        assert_eq!(clean_name(Some(&Value::from("  a   b "))).ok().as_deref(), Some("a b"));
        assert!(clean_name(Some(&Value::from("   "))).is_err());
        assert!(clean_name(Some(&Value::from("x".repeat(61)))).is_err());
        assert!(clean_name(None).is_err());
    }
}
