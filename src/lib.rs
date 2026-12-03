//! gasho-hub (the Gasho server) on Laravel Rust (Gasho.Hub#4).
//!
//! The application is Laravel Rust's (app.rs); the WebSocket relay (relay/) and the files of the screen (web.rs) are
//! plain axum, put in front of the router that `into_router()` returns (serve.rs), and do not depend on Laravel Rust.
pub mod app;
pub mod auth;
pub mod catalog;
pub mod config;
pub mod db;
pub mod install;
pub mod installer;
pub mod js;
pub mod latest;
pub mod media;
pub mod netallow;
pub mod notify;
pub mod plugins;
pub mod push;
pub mod relay;
pub mod release;
pub mod self_update;
pub mod serve;
pub mod service;
pub mod store;
pub mod tar;
pub mod timers;
pub mod web;

/// The version of this gasho-hub: x.y.z, x fixed at 1 (the TypeScript one is npm's 0.x). scripts/release.ts writes it
/// when it releases (Gasho.Hub#4); `version` says it, and an update checks it.
pub const VERSION: &str = "1.0.0";
