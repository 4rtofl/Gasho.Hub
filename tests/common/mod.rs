//! What the tests of the application share: an application of the Gasho server on a hub.db of its own.
#![allow(dead_code)]
use std::path::PathBuf;
use std::sync::atomic::{AtomicU32, Ordering};

use gasho_hub::netallow::{AllowList, parse_nets};
use gasho_hub::store::Store;
use laravel::Application;

/// A folder of this test process's own.
pub fn temp_dir() -> PathBuf {
    let dir = std::env::temp_dir().join(format!("gasho-hub-tests-{}", std::process::id()));
    std::fs::create_dir_all(&dir).unwrap();
    dir
}

/// The Gasho server's application (`app::serving`), on a new hub.db, allowing the LAN, with no screen.
pub fn hub() -> Application {
    static NEXT: AtomicU32 = AtomicU32::new(0);
    let db = temp_dir().join(format!("hub-{}.db", NEXT.fetch_add(1, Ordering::Relaxed)));
    let _ = std::fs::remove_file(&db);
    let allow = AllowList::new(&parse_nets(None)).unwrap();
    gasho_hub::app::serving(&db, allow, temp_dir().join("web")).create()
}

/// hub.db migrated as the Gasho server migrates it as it starts, and the store on it. Inside the test's application.
pub async fn store() -> Store {
    let db = laravel::db::default_connection().unwrap();
    gasho_hub::db::migrate(&db, &gasho_hub::app::migrations())
        .await
        .unwrap();
    Store::new(db)
}
