use laravel::auth::{Authenticate, Authenticated};
use laravel::prelude::*;

use crate::guard::{Device, DeviceCookie};

pub fn api(route: &mut Router) {
    route.middleware(Authenticate::via::<DeviceCookie>()).group(|route| {
        route.get("/me", me);
    });
}

async fn me(Authenticated(device): Authenticated<Device>) -> Json<Device> {
    Json(device)
}
