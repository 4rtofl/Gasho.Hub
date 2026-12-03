//! Where gasho-hub keeps its database and where it listens: the environment variables of the TypeScript gasho-hub
//! (4rtofl/Gasho 3cbef57, apps/hub/src/config.ts), with the same defaults.
use std::path::PathBuf;

#[derive(Clone, Debug)]
pub struct Config {
    pub host: String,
    pub port: u16,
    pub db_file: PathBuf,
}

/// `~/.local/share/gasho`, where the TypeScript gasho-hub keeps its database.
fn data_dir() -> PathBuf {
    let home = std::env::var_os("HOME").map(PathBuf::from).unwrap_or_default();
    home.join(".local").join("share").join("gasho")
}

/// GASHO_DB, or `~/.local/share/gasho/hub.db`.
pub fn db_file() -> PathBuf {
    std::env::var_os("GASHO_DB").map(PathBuf::from).unwrap_or_else(|| data_dir().join("hub.db"))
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
            db_file: db_file(),
        })
    }
}
