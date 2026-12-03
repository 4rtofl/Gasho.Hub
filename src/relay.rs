//! The WebSocket relay (`/ws/client`, `/ws/daemon`; hub.ts of the TypeScript gasho-hub), in plain axum: Laravel Rust
//! offers WebSockets only as Reverb (the Pusher protocol). It does not depend on Laravel Rust, so that leaving
//! `into_router()` (Gasho.Hub#4, "決めること") would change only serve.rs. The relay itself comes in step 4 of #4.
use axum::Router;

/// The largest message (ws's maxPayload in the TypeScript gasho-hub): 16 MB.
pub const MAX_MESSAGE: usize = 16 * 1024 * 1024;

pub fn routes() -> Router {
    Router::new()
}
