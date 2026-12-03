//! The scenes of Gasho.Hub#4's "場面の一覧" marked R that need hub.db: what apps/hub/test (4rtofl/Gasho 3cbef57) checks
//! by calling the store, with the clock given.
mod common;

use common::{hub, store};
use gasho_hub::store::DeviceKind;
use laravel::Application;
use serde_json::json;

/// apps/hub/test/auth.test.ts:56: devices verify only with their own token and kind, and stop working when revoked.
#[laravel::test(app = hub)]
async fn store_devices_verify_only_with_their_own_token_and_kind_and_stop_working_when_revoked(_app: Application) {
    let store = store().await;
    let now = 1_796_083_200_000;
    let (device, token) = store.create_device(DeviceKind::Browser, "iPhone", now).await.unwrap();
    let verify = async |token: &str, kind: Option<DeviceKind>| {
        store
            .verify_device(&device.id, token, kind)
            .await
            .unwrap()
            .map(|d| d.name)
    };
    assert_eq!(verify(&token, None).await.as_deref(), Some("iPhone"));
    assert_eq!(verify(&token, Some(DeviceKind::Machine)).await, None);
    assert_eq!(verify(&format!("{token}x"), None).await, None);
    assert!(store.rename_device(&device.id, "iPhone 17").await.unwrap());
    assert_eq!(store.list_devices().await.unwrap()[0].name, "iPhone 17");
    assert!(store.revoke_device(&device.id, now).await.unwrap());
    assert_eq!(verify(&token, None).await, None);
    assert!(store.list_devices().await.unwrap().is_empty());
}

/// apps/hub/test/hub.test.ts:1677: days older than the heatmap shows are forgotten, and so are a working server's when
/// its registration is revoked. The clock is the test's: 2026-11-18T03:00:00Z.
#[laravel::test(app = hub)]
async fn days_older_than_the_heatmap_shows_are_forgotten_and_so_are_a_working_servers_when_it_is_revoked(
    _app: Application,
) {
    let store = store().await;
    let now = 1_794_970_800_000;
    let (machine, _) = store.create_device(DeviceKind::Machine, "m", now).await.unwrap();
    let days = [("2025-11-12".to_owned(), 1), ("2025-11-13".to_owned(), 2)];
    store.save_token_days(&machine.id, &days, now).await.unwrap();
    assert_eq!(
        serde_json::Value::Object(store.token_days(now).await.unwrap()),
        json!({ machine.id.clone(): [["2025-11-13", 2]] })
    );
    store.revoke_device(&machine.id, now).await.unwrap();
    assert!(store.token_days(now).await.unwrap().is_empty());
}

/// apps/hub/test/push.test.ts:91, its first part: the VAPID keys are made once and kept (the header is push.rs's).
#[laravel::test(app = hub)]
async fn the_vapid_keys_are_made_once_and_kept(_app: Application) {
    let store = store().await;
    let keys = gasho_hub::push::vapid_keys(&store).await.unwrap();
    let again = gasho_hub::push::vapid_keys(&store).await.unwrap();
    assert_eq!(again.public_key, keys.public_key);
    assert_eq!(again.secret.to_bytes(), keys.secret.to_bytes());
}
