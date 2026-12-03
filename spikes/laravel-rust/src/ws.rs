//! A WebSocket route of plain axum, put in front of the Laravel Rust router: Laravel Rust offers WebSockets only as
//! Reverb (the Pusher protocol). This module does not depend on Laravel Rust. `/ws/echo` sends back every message as it
//! came (text as text, binary as binary), up to 16 MB, and says the size of a big one first.
use axum::Router;
use axum::extract::ws::{Message, WebSocket, WebSocketUpgrade};
use axum::response::Response;
use axum::routing::get;

/// The largest message of the TypeScript gasho-hub (ws's maxPayload): 16 MB, and a little for the frame.
pub const MAX_MESSAGE: usize = 16 * 1024 * 1024 + 1024;

pub fn routes() -> Router {
    Router::new().route("/ws/echo", get(echo))
}

async fn echo(upgrade: WebSocketUpgrade) -> Response {
    upgrade.max_message_size(MAX_MESSAGE).max_frame_size(MAX_MESSAGE).on_upgrade(serve)
}

async fn serve(mut socket: WebSocket) {
    while let Some(Ok(message)) = socket.recv().await {
        let reply = match message {
            Message::Text(_) | Message::Binary(_) => message,
            Message::Close(_) => break,
            _ => continue,
        };
        if socket.send(reply).await.is_err() {
            break;
        }
    }
}
