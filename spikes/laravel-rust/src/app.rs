//! The Laravel Rust application: its migrations and its HTTP API. The WebSocket routes are not part of it (ws.rs).
use laravel::foundation::ApplicationBuilder;

pub fn configure() -> ApplicationBuilder {
    laravel::Application::configure()
        .with_migrations(laravel::db::migrations!("database/migrations"))
        // The TypeScript gasho-hub serves any host name (a LAN address, a tailnet name) and limits who may connect by
        // their address instead (netallow.ts); TrustHosts would answer 400 to any host but APP_URL's.
        // `#[singleton]` on the guard is not found by this binary's own start: registered here instead.
        .with_services(|app| {
            app.instance(crate::guard::DeviceCookie);
        })
        .with_middleware(|middleware, _| {
            middleware.trust_hosts(["*"]);
        })
        .with_routing(|routing, _| {
            routing.api(crate::routes::api);
        })
}
