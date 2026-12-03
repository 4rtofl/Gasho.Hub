//! The timers of gasho-hub, as tasks of Laravel Rust's scheduler (`laravel::schedule`): old rows forgotten every hour,
//! the plugin catalog read every 6 hours, the latest versions looked up every 30 minutes.
//!
//! Laravel Rust's scheduler runs its tasks at the minutes of a cron expression, in `schedule:run`, which
//! `schedule:work` starts every minute as a process of its own. The TypeScript gasho-hub's timers (`setInterval`)
//! count from when the Gasho server started instead, and the catalog and the latest versions live in the server's
//! memory, where the relay passes them on to browsers. So, to keep when each runs as it was:
//!
//! - the server runs `schedule:run` itself, in its own process, at the start of every minute ([`drive`]);
//! - each task is checked every second (`every_second`), and runs when its interval from the start has passed
//!   ([`Every`]): one interval after the start, then every interval, as `setInterval` and `tokio::time::interval`;
//! - what each runs on is set once the server has it ([`Timers::start`]); the first run, at the start, is the
//!   server's (serve.rs, relay/mod.rs), as before.
//!
//! Not here, and why:
//!
//! - the relay's heartbeat and its check of revocations made from the command line (every 30 s, relay/mod.rs): the
//!   relay does not depend on Laravel Rust (Gasho.Hub#4, "`into_router()` に頼ってよいか"), so that only its seam
//!   (serve.rs) is to change if `into_router()` goes; and a connection's heartbeat is that connection's;
//! - the time-outs the relay waits with (relay/hub.rs `after`), the settling of the plugin folders' changes
//!   (plugins.rs): each waits once, for one thing, rather than repeating.
use std::sync::{Arc, Mutex, OnceLock, PoisonError};
use std::time::Duration;

use futures_util::future::BoxFuture;
use laravel::schedule::Schedule;
use tokio::time::Instant;

/// How often old events and notifications are forgotten (`Store::prune`).
pub const PRUNE_EVERY: Duration = Duration::from_secs(3600);

/// Something that is due every `interval`, counted from when it starts.
#[derive(Debug)]
pub struct Every {
    interval: Duration,
    /// When it is due next; none before it starts.
    next: Mutex<Option<Instant>>,
}

impl Every {
    pub const fn new(interval: Duration) -> Self {
        Self {
            interval,
            next: Mutex::new(None),
        }
    }

    pub const fn interval(&self) -> Duration {
        self.interval
    }

    /// Starts counting: it is due one interval from now.
    pub fn start(&self) {
        *self.lock() = Some(Instant::now() + self.interval);
    }

    /// Whether it is due now. When it is, it is next due one interval after the time it was due (not after now), so it
    /// does not drift; times it missed altogether are not made up.
    pub fn due(&self) -> bool {
        let now = Instant::now();
        let mut next = self.lock();
        match *next {
            Some(at) if at <= now => {
                let mut after = at + self.interval;
                while after <= now {
                    after += self.interval;
                }
                *next = Some(after);
                true
            }
            _ => false,
        }
    }

    fn lock(&self) -> std::sync::MutexGuard<'_, Option<Instant>> {
        self.next.lock().unwrap_or_else(PoisonError::into_inner)
    }
}

type Work = Arc<dyn Fn() -> BoxFuture<'static, ()> + Send + Sync>;

/// A task of the scheduler: its name, how often it runs, and what it runs (once the server has set it).
pub struct Timer {
    pub name: &'static str,
    every: Every,
    work: OnceLock<Work>,
}

impl Timer {
    const fn new(name: &'static str, interval: Duration) -> Self {
        Self {
            name,
            every: Every::new(interval),
            work: OnceLock::new(),
        }
    }

    pub const fn interval(&self) -> Duration {
        self.every.interval()
    }

    /// Sets what it runs, and starts counting its interval from now.
    pub fn start<F, Fut>(&self, work: F)
    where
        F: Fn() -> Fut + Send + Sync + 'static,
        Fut: Future<Output = ()> + Send + 'static,
    {
        let work: Work = Arc::new(move || Box::pin(work()));
        if self.work.set(work).is_ok() {
            self.every.start();
        }
    }

    /// Whether it runs now: it has started, and its interval has passed.
    fn due(&self) -> bool {
        self.work.get().is_some() && self.every.due()
    }

    async fn run(&self) {
        if let Some(work) = self.work.get().cloned() {
            work().await;
        }
    }
}

/// The timers of a Gasho server.
pub struct Timers {
    /// Old events and notifications forgotten.
    pub prune: Timer,
    /// The plugin catalog read again (catalog.rs).
    pub catalog: Timer,
    /// The latest published versions looked up again (latest.rs).
    pub latest: Timer,
}

impl Default for Timers {
    fn default() -> Self {
        Self {
            prune: Timer::new("prune", PRUNE_EVERY),
            catalog: Timer::new("catalog", crate::catalog::READ_EVERY),
            latest: Timer::new("latest", crate::latest::LATEST_INTERVAL),
        }
    }
}

/// Picks one of the timers.
type Pick = fn(&Timers) -> &Timer;

/// The timers, in the order the scheduler lists them.
const ALL: [Pick; 3] = [|t| &t.prune, |t| &t.catalog, |t| &t.latest];

/// Adds the timers to the scheduler, each checked every second and run when it is due. A timer that has not started
/// (the command line, which builds the same application) never runs.
pub fn define(schedule: &mut Schedule, timers: &Arc<Timers>) {
    for pick in ALL {
        let (run, due) = (timers.clone(), timers.clone());
        schedule
            .call(move || {
                let timers = run.clone();
                async move { pick(&timers).run().await }
            })
            .name(pick(timers).name)
            .every_second()
            .when(move || {
                let timers = due.clone();
                async move { pick(&timers).due() }
            });
    }
}

/// How long until the next minute starts, by the clock.
fn until_next_minute() -> Duration {
    let ms = u64::try_from(crate::auth::now_ms().rem_euclid(60_000)).unwrap_or(0);
    Duration::from_millis(60_000 - ms)
}

/// Runs the scheduler (`schedule:run`) at the start of every minute, in this process, as `schedule:work` does in
/// processes of its own: the timers work on what this process holds. A run lasts until its minute ends (the tasks are
/// checked every second); a failed run is logged.
pub fn drive(app: laravel::Application) {
    use laravel::testing::MakesConsoleRequests as _;
    tokio::spawn(async move {
        loop {
            tokio::time::sleep(until_next_minute()).await;
            let app = app.clone();
            tokio::spawn(async move {
                // The scheduler's command, run as a command of the application (its output kept, not printed).
                let run = app.command("schedule:run").await;
                if run.exit_code() != 0 {
                    crate::serve::log(&format!("the scheduler failed: {}", run.error_output().trim()));
                }
            });
        }
    });
}

#[cfg(test)]
mod tests {
    use super::*;

    #[tokio::test(start_paused = true)]
    async fn due_one_interval_after_the_start_and_every_interval_after() {
        let every = Every::new(Duration::from_secs(60));
        assert!(!every.due(), "not before it starts");
        every.start();
        assert!(!every.due());
        tokio::time::advance(Duration::from_secs(59)).await;
        assert!(!every.due());
        tokio::time::advance(Duration::from_secs(1)).await;
        assert!(every.due());
        assert!(!every.due(), "once");
        // Checked late, it is still due 60 s after the last time it was due, not after it was checked.
        tokio::time::advance(Duration::from_secs(70)).await;
        assert!(every.due());
        tokio::time::advance(Duration::from_secs(49)).await;
        assert!(!every.due());
        tokio::time::advance(Duration::from_secs(1)).await;
        assert!(every.due());
        // Times missed altogether are not made up.
        tokio::time::advance(Duration::from_secs(600)).await;
        assert!(every.due());
        assert!(!every.due());
    }

    #[test]
    fn the_intervals_are_the_typescript_gasho_hubs() {
        let t = Timers::default();
        assert_eq!(t.prune.interval(), Duration::from_secs(3600));
        assert_eq!(t.catalog.interval(), Duration::from_secs(6 * 3600));
        assert_eq!(t.latest.interval(), Duration::from_secs(30 * 60));
    }
}
