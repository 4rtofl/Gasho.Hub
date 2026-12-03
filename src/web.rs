//! What gasho-hub serves over HTTP: the API (Laravel Rust's routes, under `/api`) and, in plain axum in front of
//! them, the files of the screen, `/plugins/` and `/media/`. Both come in step 4 of Gasho.Hub#4.
use axum::Router;
use laravel::prelude::Router as Routes;

/// The files of the screen, `/plugins/` and `/media/`, served before the Laravel Rust routes.
pub fn files() -> Router {
    Router::new()
}

/// The routes of the API (`/api/...`).
pub fn api(_route: &mut Routes) {}
