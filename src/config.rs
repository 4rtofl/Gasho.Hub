//! gasho-hub's settings: the environment variables of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57,
//! apps/hub/src/config.ts), with the same defaults.
use std::path::PathBuf;

use crate::netallow;

#[derive(Clone, Debug)]
pub struct Config {
    pub host: String,
    pub port: u16,
    /// GASHO_ALLOW_NETS, with its aliases expanded.
    pub allow_nets: Vec<String>,
    pub db_file: PathBuf,
    /// The built screen (GASHO_WEB_DIST).
    pub web_dist: PathBuf,
}

fn home() -> PathBuf {
    std::env::var_os("HOME").map(PathBuf::from).unwrap_or_default()
}

/// `~/.local/share/gasho`, where the TypeScript gasho-hub keeps its database.
fn data_dir() -> PathBuf {
    home().join(".local").join("share").join("gasho")
}

/// GASHO_DB, or `~/.local/share/gasho/hub.db`.
pub fn db_file() -> PathBuf {
    std::env::var_os("GASHO_DB").map(PathBuf::from).unwrap_or_else(|| data_dir().join("hub.db"))
}

/// GASHO_WEB_DIST, or the screen beside the program (`<version>/web` beside `<version>/bin/gasho-hub`), as the
/// TypeScript gasho-hub's package keeps it beside `lib/`.
pub fn web_dist() -> PathBuf {
    if let Some(dir) = std::env::var_os("GASHO_WEB_DIST") {
        return PathBuf::from(dir);
    }
    let exe = std::env::current_exe().unwrap_or_default();
    exe.parent().and_then(std::path::Path::parent).map(|p| p.join("web")).unwrap_or_else(|| PathBuf::from("web"))
}

impl Config {
    /// # Errors
    ///
    /// When GASHO_HUB_PORT is not a port.
    pub fn from_env() -> Result<Self, String> {
        let port = match std::env::var("GASHO_HUB_PORT") {
            Ok(p) => p.parse().map_err(|_| format!("GASHO_HUB_PORT is not a port: {p}"))?,
            Err(_) => 7740,
        };
        Ok(Self {
            // Listens on the LAN by default; which source addresses are served is GASHO_ALLOW_NETS's to say.
            host: std::env::var("GASHO_HUB_HOST").unwrap_or_else(|_| "0.0.0.0".into()),
            port,
            allow_nets: netallow::parse_nets(std::env::var("GASHO_ALLOW_NETS").ok().as_deref()),
            db_file: db_file(),
            web_dist: web_dist(),
        })
    }
}
