//! gasho-hub (the Gasho server) on Laravel Rust (Gasho.Hub#4).
//!
//! The application is Laravel Rust's (app.rs); the WebSocket relay (relay.rs) and the files of the screen (web.rs) are
//! plain axum, put in front of the router that `into_router()` returns (serve.rs), and do not depend on Laravel Rust.
pub mod app;
pub mod auth;
pub mod config;
pub mod db;
pub mod netallow;
pub mod relay;
pub mod serve;
pub mod store;
pub mod web;

/// The version of this gasho-hub.
pub const VERSION: &str = env!("CARGO_PKG_VERSION");
