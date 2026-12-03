//! The timers of gasho-hub (timers.rs) as tasks of Laravel Rust's scheduler: run by `schedule:run`, each one interval
//! after it started and every interval after, not before it started. The clock is tokio's, paused and moved by the
//! test.
use std::sync::Arc;
use std::sync::atomic::{AtomicUsize, Ordering};
use std::time::Duration;

use gasho_hub::timers::{self, Timers};
use laravel::testing::MakesConsoleRequests;

/// An application with only the timers, without a database: the scheduler is all this needs.
fn app(t: &Arc<Timers>) -> laravel::Application {
    let t = t.clone();
    laravel::Application::configure()
        .replace_env(laravel::config::Env::default())
        .with_schedule(move |schedule, _| timers::define(schedule, &t))
        .create()
}

fn counter() -> (
    Arc<AtomicUsize>,
    impl Fn() -> std::future::Ready<()> + Send + Sync + 'static,
) {
    let n = Arc::new(AtomicUsize::new(0));
    let counted = n.clone();
    (n, move || {
        counted.fetch_add(1, Ordering::SeqCst);
        std::future::ready(())
    })
}

/// One run of the scheduler, as the Gasho server starts one every minute; it lasts until the minute ends.
async fn run(app: &laravel::Application) {
    let run = app.command("schedule:run").await;
    assert_eq!(run.exit_code(), 0, "{}", run.error_output());
}

async fn advance(seconds: u64) {
    tokio::time::advance(Duration::from_secs(seconds)).await;
}

#[laravel::test]
async fn the_timers_run_through_the_scheduler_every_interval_from_their_start() {
    tokio::time::pause();
    let t = Arc::new(Timers::default());
    let app = app(&t);
    let listed = app.command("schedule:list --json").await;
    let tasks: serde_json::Value = serde_json::from_str(listed.output()).unwrap();
    let names: Vec<&str> = tasks
        .as_array()
        .unwrap()
        .iter()
        .map(|task| task["description"].as_str().unwrap())
        .collect();
    assert_eq!(names, ["prune", "catalog", "latest"]);

    // Not started (the command line builds the same application): nothing runs.
    run(&app).await;
    let (prune, count_prune) = counter();
    let (catalog, count_catalog) = counter();
    let (latest, count_latest) = counter();
    t.prune.start(count_prune);
    t.catalog.start(count_catalog);
    t.latest.start(count_latest);
    let counts = || {
        [
            prune.load(Ordering::SeqCst),
            catalog.load(Ordering::SeqCst),
            latest.load(Ordering::SeqCst),
        ]
    };
    // Each run lasts until its minute ends; a minute at most.
    run(&app).await;
    assert_eq!(counts(), [0, 0, 0]);

    // 30 minutes from the start: the latest versions.
    advance(30 * 60).await;
    run(&app).await;
    assert_eq!(counts(), [0, 0, 1]);
    run(&app).await;
    assert_eq!(counts(), [0, 0, 1], "once");

    // An hour: old rows, and the latest versions again.
    advance(30 * 60).await;
    run(&app).await;
    assert_eq!(counts(), [1, 0, 2]);

    // 6 hours: the catalog.
    advance(5 * 3600).await;
    run(&app).await;
    assert_eq!(counts(), [2, 1, 3], "times missed are not made up");
}
