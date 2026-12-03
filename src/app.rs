//! The Laravel Rust application: its database, its migrations, and its HTTP API.
use std::path::{Path, PathBuf};

use laravel::foundation::ApplicationBuilder;

use crate::netallow::AllowList;
use crate::store::Store;
use crate::web::Web;

/// The application, on the database `db_file`. What it reads is set here rather than left to a `.env` in the folder it
/// runs from, so that no stray file changes which database it opens.
pub fn configure(db_file: &Path) -> ApplicationBuilder {
    configure_mode(db_file, "rwc")
}

/// The application on the database `db_file` opened read only, to copy it while another Gasho server keeps it (an
/// install that takes over from it: installer.rs).
pub fn configure_read_only(db_file: &Path) -> ApplicationBuilder {
    configure_mode(db_file, "ro")
}

fn configure_mode(db_file: &Path, mode: &str) -> ApplicationBuilder {
    laravel::Application::configure()
        .with_envs([
            ("APP_ENV", "production".to_owned()),
            ("DB_CONNECTION", "sqlite".to_owned()),
            ("DATABASE_URL", format!("sqlite://{}?mode={mode}", db_file.display())),
        ])
        .with_migrations(migrations())
        // The TypeScript gasho-hub serves any host name (a LAN address, a tailnet name) and limits who may connect by
        // their address instead (netallow.ts); TrustHosts would answer 400 to any host but APP_URL's.
        // Laravel Rust's global middleware change what the TypeScript gasho-hub answers: SecurityHeaders adds headers,
        // TrimStrings and ConvertEmptyStringsToNull change the input, HandleCors answers other origins, SpoofMethods
        // takes a method from a form field, and TrustHosts answers 400 to any host name but APP_URL's (the TypeScript
        // gasho-hub serves any: a LAN address, a tailnet name). Who may connect is checked by address instead
        // (netallow.rs, serve.rs).
        .with_middleware(|middleware, _| {
            use laravel::http::middleware::{
                ConvertEmptyStringsToNull, HandleCors, SecurityHeaders, SpoofMethods, TrimStrings, TrustHosts,
            };
            // The kernel removes the X-Forwarded-* headers of proxies it does not trust; the TypeScript gasho-hub reads
            // X-Forwarded-Proto from anyone, only to mark the device cookie Secure behind an HTTPS proxy (Tailscale
            // serve and the like). Who sent the request stays the socket's address (ConnectInfo) all the same.
            middleware.trust_proxies(["*"]);
            middleware
                .remove::<SecurityHeaders>()
                .remove::<TrustHosts>()
                .remove::<HandleCors>()
                .remove::<SpoofMethods>()
                .remove::<TrimStrings>()
                .remove::<ConvertEmptyStringsToNull>();
        })
        .with_routing(|routing, _| {
            routing.api(crate::web::api);
        })
}

/// The application as the Gasho server runs it: [`configure`], with what the routes of the API share ([`Web`]): the
/// store on the application's database, who may connect, and the screen's folder. It is made the first time a route
/// asks for it, in the application's context, so each application (each test's) has its own.
pub fn serving(db_file: &Path, allow: AllowList, web_dist: PathBuf) -> ApplicationBuilder {
    configure(db_file).with_services(move |services| {
        services.singleton(move |_| {
            let (allow, web_dist) = (allow.clone(), web_dist.clone());
            async move { Ok(Web::new(Store::current()?, allow, web_dist)) }
        });
    })
}

/// The migrations of hub.db, in name order.
pub fn migrations() -> laravel::db::Migrations {
    laravel::db::migrations!("database/migrations")
}
