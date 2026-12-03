//! The HTTP API of gasho-hub (web.rs), through Laravel Rust's test client: what apps/hub/test (4rtofl/Gasho 3cbef57,
//! server.test.ts and auth.test.ts) checks of `/api/*`, so that `cargo test` alone checks pairing, `/api/me`, revoking
//! and the shape of errors. The comparison with the TypeScript gasho-hub is tests/parity's; this checks the Laravel Rust
//! routes on their own, without a server or a socket. Who may connect (netallow) is checked in front of the routes
//! (serve.rs), so not here.
mod common;

use common::{hub, store};
use gasho_hub::auth::now_ms;
use laravel::testing::TestResponse;
use laravel::testing::prelude::*;
use serde_json::Value;

const HOST: &str = "hub.local:7740";

/// A new pairing code, as `gasho-hub pair` gives one.
async fn code() -> String {
    store().await.create_pairing_code("cli", now_ms()).await.unwrap().code
}

/// The `gasho_device` cookie a response sets, as a browser sends it back.
fn cookie_of(res: &TestResponse) -> String {
    let set = res.header("set-cookie").expect("a cookie is set");
    set.split(';').next().unwrap().to_owned()
}

/// Registers a browser named `name`; its cookie.
async fn browser(app: &Application, name: &str) -> String {
    let code = code().await;
    let res = app
        .post("/api/pair")
        .header("host", HOST)
        .json(json!({ "code": code, "kind": "browser", "name": name }))
        .await;
    res.assert_status(201);
    cookie_of(&res)
}

#[laravel::test(app = hub)]
async fn health_says_the_version(app: Application) {
    store().await;
    app.get("/api/health")
        .await
        .assert_ok()
        .assert_header("cache-control", "no-store")
        .assert_header("content-type", "application/json; charset=utf-8")
        .assert_exact_json(json!({ "ok": true, "version": gasho_hub::VERSION }));
    // Each route answers its own method only.
    app.post("/api/health")
        .json(json!({}))
        .await
        .assert_not_found()
        .assert_exact_json(json!({ "error": "not found" }));
    app.get("/api/nope")
        .await
        .assert_not_found()
        .assert_exact_json(json!({ "error": "not found" }));
}

#[laravel::test(app = hub)]
async fn a_browser_pairs_with_a_code_once_and_gets_a_cookie(app: Application) {
    let code = code().await;
    let res = app
        .post("/api/pair")
        .header("host", HOST)
        .json(json!({ "code": code.to_lowercase().replace('-', " "), "kind": "browser", "name": "  My   Phone " }))
        .await;
    res.assert_status(201).assert_json_missing_path("token");
    assert_eq!(res.json()["name"], json!("My Phone"));
    let id = res.json()["deviceId"].as_str().unwrap().to_owned();
    let set = res.header("set-cookie").unwrap().to_owned();
    assert!(set.starts_with(&format!("gasho_device={id}.")), "{set}");
    assert!(
        set.ends_with("; Path=/; HttpOnly; SameSite=Strict; Max-Age=34560000"),
        "{set}"
    );
    // A code works once.
    app.post("/api/pair")
        .header("host", HOST)
        .json(json!({ "code": code, "kind": "browser", "name": "again" }))
        .await
        .assert_status(400)
        .assert_exact_json(json!({ "error": "the code is wrong, used or expired" }));
}

#[laravel::test(app = hub)]
async fn behind_https_the_cookie_is_secure(app: Application) {
    let code = code().await;
    let res = app
        .post("/api/pair")
        .header("host", HOST)
        .header("x-forwarded-proto", "https")
        .json(json!({ "code": code, "kind": "browser", "name": "b" }))
        .await;
    res.assert_status(201);
    let set = res.header("set-cookie").unwrap();
    assert!(set.ends_with("; Max-Age=34560000; Secure"), "{set}");
}

#[laravel::test(app = hub)]
async fn a_working_server_pairs_and_gets_its_token_in_the_answer(app: Application) {
    let code = code().await;
    let res = app
        .post("/api/pair")
        .header("host", HOST)
        .json(json!({ "code": code, "kind": "machine", "name": "server" }))
        .await;
    res.assert_status(201).assert_header_missing("set-cookie");
    let body = res.json();
    let token = body["token"].as_str().unwrap();
    let id = body["deviceId"].as_str().unwrap();
    let verified = store()
        .await
        .verify_device(id, token, Some(gasho_hub::store::DeviceKind::Machine))
        .await
        .unwrap();
    assert_eq!(verified.map(|d| d.name).as_deref(), Some("server"));
}

#[laravel::test(app = hub)]
async fn pairing_says_what_is_wrong(app: Application) {
    let code = code().await;
    let pair = |body: Value| app.post("/api/pair").header("host", HOST).json(body);
    pair(json!({ "code": code, "kind": "phone", "name": "x" }))
        .await
        .assert_status(400)
        .assert_exact_json(json!({ "error": "kind must be browser or machine" }));
    pair(json!({ "code": code, "kind": "browser", "name": " " }))
        .await
        .assert_status(400)
        .assert_exact_json(json!({ "error": "name must be 1-60 characters" }));
    pair(json!({ "code": code, "kind": "browser", "name": "x".repeat(61) }))
        .await
        .assert_status(400)
        .assert_exact_json(json!({ "error": "name must be 1-60 characters" }));
    app.post("/api/pair")
        .header("host", HOST)
        .header("content-type", "application/json")
        .body("{")
        .await
        .assert_status(400)
        .assert_exact_json(json!({ "error": "invalid JSON" }));
    app.post("/api/pair")
        .header("host", HOST)
        .header("content-type", "application/json")
        .body(vec![b' '; 64 * 1024 + 1])
        .await
        .assert_status(413)
        .assert_exact_json(json!({ "error": "request too large" }));
    // Forms cannot send JSON: a change must be JSON, from the same origin.
    app.post("/api/pair")
        .header("host", HOST)
        .form([("code", code.as_str())])
        .await
        .assert_status(415)
        .assert_exact_json(json!({ "error": "send application/json" }));
    pair(json!({ "code": code, "kind": "browser", "name": "x" }))
        .header("origin", "https://evil.example")
        .await
        .assert_status(403)
        .assert_exact_json(json!({ "error": "cross-origin request" }));
    pair(json!({ "code": code, "kind": "browser", "name": "x" }))
        .header("origin", "nope")
        .await
        .assert_status(403)
        .assert_exact_json(json!({ "error": "bad origin" }));
    // The code was not used by any of these.
    pair(json!({ "code": code, "kind": "browser", "name": "x" }))
        .header("origin", format!("http://{HOST}"))
        .await
        .assert_status(201);
}

#[laravel::test(app = hub)]
async fn wrong_codes_are_limited_per_address(app: Application) {
    store().await;
    let attempt = |ip: [u8; 4]| {
        app.post("/api/pair")
            .header("host", HOST)
            .with_ip(ip)
            .json(json!({ "code": "AAAA-AAAA", "kind": "browser", "name": "x" }))
    };
    for _ in 0..10 {
        attempt([192, 168, 1, 5]).await.assert_status(400);
    }
    attempt([192, 168, 1, 5])
        .await
        .assert_status(429)
        .assert_exact_json(json!({ "error": "too many attempts; wait a few minutes" }));
    // Another address is not held back, and a right code from the blocked one is refused too.
    attempt([192, 168, 1, 6]).await.assert_status(400);
    let code = code().await;
    app.post("/api/pair")
        .header("host", HOST)
        .with_ip([192, 168, 1, 5])
        .json(json!({ "code": code, "kind": "browser", "name": "x" }))
        .await
        .assert_status(429);
}

#[laravel::test(app = hub)]
async fn me_is_the_browser_of_the_cookie(app: Application) {
    let cookie = browser(&app, "Laptop").await;
    let res = app.get("/api/me").header("cookie", &cookie).await;
    res.assert_ok()
        .assert_json(json!({ "kind": "browser", "name": "Laptop", "current": true }));
    let me = res.json();
    assert!(me["id"].as_str().is_some_and(|id| id.len() == 36));
    assert!(me["createdAt"].as_i64().is_some());
    let unknown = json!({ "error": "this browser is not registered" });
    app.get("/api/me")
        .await
        .assert_unauthorized()
        .assert_exact_json(&unknown);
    app.get("/api/me")
        .header("cookie", format!("{cookie}x"))
        .await
        .assert_unauthorized()
        .assert_exact_json(&unknown);
    // A working server's token is not a browser's cookie.
    let code = code().await;
    let machine = app
        .post("/api/pair")
        .header("host", HOST)
        .json(json!({ "code": code, "kind": "machine", "name": "server" }))
        .await
        .json();
    app.get("/api/me")
        .header(
            "cookie",
            format!(
                "gasho_device={}.{}",
                machine["deviceId"].as_str().unwrap(),
                machine["token"].as_str().unwrap()
            ),
        )
        .await
        .assert_unauthorized();
}

#[laravel::test(app = hub)]
async fn a_registered_browser_lists_renames_and_revokes_devices(app: Application) {
    let mine = browser(&app, "Laptop").await;
    let other = browser(&app, "Phone").await;
    let list = app.get("/api/devices").header("cookie", &mine).await;
    list.assert_ok().assert_json_count(2);
    let devices = list.json();
    let current: Vec<(&str, bool)> = devices
        .as_array()
        .unwrap()
        .iter()
        .map(|d| (d["name"].as_str().unwrap(), d["current"].as_bool().unwrap()))
        .collect();
    assert_eq!(current, [("Laptop", true), ("Phone", false)]);
    let phone = devices[1]["id"].as_str().unwrap().to_owned();

    // A new code for another device.
    let code = app
        .post("/api/pairing-codes")
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await;
    code.assert_created();
    assert!(code.json()["code"].as_str().is_some_and(|c| c.len() == 9));
    assert!(code.json()["expiresAt"].as_i64().is_some());

    let device = format!("/api/devices/{phone}");
    app.patch(&device)
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({ "name": "Old Phone" }))
        .await
        .assert_ok()
        .assert_exact_json(json!({ "ok": true }));
    app.get("/api/me")
        .header("cookie", &other)
        .await
        .assert_json(json!({ "name": "Old Phone" }));

    // Revoking another device leaves this browser's cookie alone; the revoked one is not registered any more.
    app.delete(&device)
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await
        .assert_ok()
        .assert_exact_json(json!({ "ok": true }))
        .assert_header_missing("set-cookie");
    app.get("/api/me").header("cookie", &other).await.assert_unauthorized();
    app.delete(&device)
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await
        .assert_not_found()
        .assert_exact_json(json!({ "error": "no such device" }));
    // Not a device id at all.
    app.delete("/api/devices/nope")
        .header("cookie", &mine)
        .await
        .assert_not_found()
        .assert_exact_json(json!({ "error": "not found" }));
}

#[laravel::test(app = hub)]
async fn revoking_itself_clears_the_cookie(app: Application) {
    let mine = browser(&app, "Laptop").await;
    let id = app.get("/api/me").header("cookie", &mine).await.json()["id"]
        .as_str()
        .unwrap()
        .to_owned();
    app.delete(format!("/api/devices/{id}"))
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await
        .assert_ok()
        .assert_header(
            "set-cookie",
            "gasho_device=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0",
        );
    app.get("/api/me").header("cookie", &mine).await.assert_unauthorized();
}

#[laravel::test(app = hub)]
async fn logging_out_revokes_the_browser_and_clears_its_cookie(app: Application) {
    let mine = browser(&app, "Laptop").await;
    app.post("/api/logout")
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await
        .assert_ok()
        .assert_exact_json(json!({ "ok": true }))
        .assert_header(
            "set-cookie",
            "gasho_device=; Path=/; HttpOnly; SameSite=Strict; Max-Age=0",
        );
    app.get("/api/me").header("cookie", &mine).await.assert_unauthorized();
    app.post("/api/logout")
        .header("host", HOST)
        .header("cookie", &mine)
        .json(json!({}))
        .await
        .assert_unauthorized();
    assert!(store().await.list_devices().await.unwrap().is_empty());
}

#[laravel::test(app = hub)]
async fn what_needs_a_registered_browser_says_so(app: Application) {
    store().await;
    let unknown = json!({ "error": "this browser is not registered" });
    app.get("/api/devices")
        .await
        .assert_unauthorized()
        .assert_exact_json(&unknown);
    app.post("/api/pairing-codes")
        .header("host", HOST)
        .json(json!({}))
        .await
        .assert_unauthorized()
        .assert_exact_json(&unknown);
    app.patch("/api/devices/00000000-0000-0000-0000-000000000000")
        .header("host", HOST)
        .json(json!({ "name": "x" }))
        .await
        .assert_unauthorized()
        .assert_exact_json(&unknown);
}
