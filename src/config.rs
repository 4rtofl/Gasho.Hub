//! gasho-hub's settings: the environment variables of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57,
//! apps/hub/src/config.ts), with the same defaults.
use std::path::{Path, PathBuf};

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
    /// The installed plugins, one folder (or link) each (GASHO_PLUGINS_DIR).
    pub plugins_dir: PathBuf,
    /// The checked versions of the plugins, served from here (GASHO_PLUGIN_CACHE).
    pub plugin_cache_dir: PathBuf,
}

fn home() -> PathBuf {
    std::env::var_os("HOME").map(PathBuf::from).unwrap_or_default()
}

/// hub.env, the Gasho server's own settings (GASHO_HUB_PORT and the like): GASHO_HUB_ENV, or
/// `$XDG_CONFIG_HOME/gasho/hub.env` (`~/.config/gasho/hub.env`); none for GASHO_HUB_ENV=off.
pub fn env_file() -> Option<PathBuf> {
    env_file_of(|name| std::env::var_os(name))
}

/// [`env_file`], with the environment `env` reads.
pub fn env_file_of(env: impl Fn(&str) -> Option<std::ffi::OsString>) -> Option<PathBuf> {
    match env("GASHO_HUB_ENV") {
        Some(v) if v == "off" => None,
        Some(v) if !v.is_empty() => Some(PathBuf::from(v)),
        _ => {
            let config = env("XDG_CONFIG_HOME")
                .filter(|c| !c.is_empty())
                .map(PathBuf::from)
                .unwrap_or_else(|| env("HOME").map(PathBuf::from).unwrap_or_default().join(".config"));
            Some(config.join("gasho").join("hub.env"))
        }
    }
}

/// The names and values of an env file, as Node.js's `process.loadEnvFile` reads one: `NAME=value` per line, `export`
/// before it, `#` comments, and values in quotes ('', "", ``; a "" value may span lines and take \n).
pub fn parse_env(text: &str) -> Vec<(String, String)> {
    let mut out = Vec::new();
    let mut rest = text;
    while !rest.is_empty() {
        let (line, after) = rest.split_once('\n').unwrap_or((rest, ""));
        rest = after;
        let line = line.trim();
        let line = line.strip_prefix("export ").unwrap_or(line);
        if line.is_empty() || line.starts_with('#') {
            continue;
        }
        let Some((key, value)) = line.split_once('=') else {
            continue;
        };
        let key = key.trim();
        if key.is_empty() {
            continue;
        }
        let value = value.trim_start();
        let quote = value.chars().next().filter(|c| ['"', '\'', '`'].contains(c));
        if let Some(q) = quote {
            let body = &value[1..];
            if let Some(end) = body.find(q) {
                let v = &body[..end];
                out.push((
                    key.to_owned(),
                    if q == '"' { v.replace("\\n", "\n") } else { v.to_owned() },
                ));
                continue;
            }
            // Its end is on a later line.
            let joined = format!("{body}\n{rest}");
            if let Some(end) = joined.find(q) {
                let v = &joined[..end];
                out.push((
                    key.to_owned(),
                    if q == '"' { v.replace("\\n", "\n") } else { v.to_owned() },
                ));
                rest = joined[end + 1..].split_once('\n').map_or("", |(_, r)| r);
                // `rest` borrows `joined`: keep what follows as owned text.
                let owned = rest.to_owned();
                return out.into_iter().chain(parse_env(&owned)).collect();
            }
        }
        let value = value.split('#').next().unwrap_or_default().trim();
        out.push((key.to_owned(), value.to_owned()));
    }
    out
}

/// Reads hub.env into the environment; a value set already (in the shell) wins. One that is there but cannot be read is
/// said on standard error. Called first, before any thread starts.
pub fn load_env_file() {
    let Some(file) = env_file() else { return };
    read_env_file(
        &file,
        |key, value| {
            if std::env::var_os(key).is_none() {
                // SAFETY: called at the start of main, before any other thread runs.
                unsafe { std::env::set_var(key, value) };
            }
        },
        |said| eprintln!("{said}"),
    );
}

/// Reads the env file `file`, giving each name and value to `set`; what cannot be read is given to `say`, but for a
/// file that is not there.
pub fn read_env_file(file: &Path, mut set: impl FnMut(&str, &str), say: impl FnOnce(String)) {
    let text = match std::fs::read(file) {
        Ok(bytes) => String::from_utf8_lossy(&bytes).into_owned(),
        // Node.js's loadEnvFile says ENOENT for a file it may not read, too, and the TypeScript gasho-hub says nothing
        // of either.
        Err(e)
            if matches!(
                e.kind(),
                std::io::ErrorKind::NotFound | std::io::ErrorKind::PermissionDenied
            ) =>
        {
            return;
        }
        Err(e) if e.raw_os_error() == Some(21) => {
            return say(format!(
                "could not read {0}: Contents of '{0}' should be a valid string.",
                file.display()
            ));
        }
        Err(e) => {
            return say(format!(
                "could not read {}: {}",
                file.display(),
                crate::js::node_error(&e, "open", file)
            ));
        }
    };
    for (key, value) in parse_env(&text) {
        set(&key, &value);
    }
}

/// `~/.local/share/gasho`, where the TypeScript gasho-hub keeps its database.
fn data_dir() -> PathBuf {
    home().join(".local").join("share").join("gasho")
}

/// GASHO_DB, or `~/.local/share/gasho/hub.db`.
pub fn db_file() -> PathBuf {
    std::env::var_os("GASHO_DB")
        .map(PathBuf::from)
        .unwrap_or_else(|| data_dir().join("hub.db"))
}

/// GASHO_PLUGINS_DIR, or `~/.local/share/gasho/plugins`.
pub fn plugins_dir() -> PathBuf {
    std::env::var_os("GASHO_PLUGINS_DIR")
        .map(PathBuf::from)
        .unwrap_or_else(|| data_dir().join("plugins"))
}

/// GASHO_PLUGIN_CACHE, or `$XDG_CACHE_HOME/gasho/hub-plugins` (`~/.cache/gasho/hub-plugins`).
pub fn plugin_cache_dir() -> PathBuf {
    if let Some(dir) = std::env::var_os("GASHO_PLUGIN_CACHE") {
        return PathBuf::from(dir);
    }
    let cache = std::env::var_os("XDG_CACHE_HOME")
        .filter(|c| !c.is_empty())
        .map(PathBuf::from)
        .unwrap_or_else(|| home().join(".cache"));
    cache.join("gasho").join("hub-plugins")
}

/// GASHO_WEB_DIST, or the screen beside the program (`<version>/web` beside `<version>/bin/gasho-hub`), as the
/// TypeScript gasho-hub's package keeps it beside `lib/`.
pub fn web_dist() -> PathBuf {
    if let Some(dir) = std::env::var_os("GASHO_WEB_DIST") {
        return PathBuf::from(dir);
    }
    let exe = std::env::current_exe().unwrap_or_default();
    exe.parent()
        .and_then(std::path::Path::parent)
        .map(|p| p.join("web"))
        .unwrap_or_else(|| PathBuf::from("web"))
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
            plugins_dir: plugins_dir(),
            plugin_cache_dir: plugin_cache_dir(),
        })
    }
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn env_files_read_as_node_reads_them() {
        let got = parse_env("A=1 # c\nexport B=\"x\\ny\" \nC='q#'\n D = sp \n#E=1\nF=`t`\nG\nH=\"one\ntwo\"\nI=2\n");
        let want: Vec<(String, String)> = [
            ("A", "1"),
            ("B", "x\ny"),
            ("C", "q#"),
            ("D", "sp"),
            ("F", "t"),
            ("H", "one\ntwo"),
            ("I", "2"),
        ]
        .iter()
        .map(|(k, v)| ((*k).to_owned(), (*v).to_owned()))
        .collect();
        assert_eq!(got, want);
    }

    /// apps/hub/test/service.test.ts:162 (4rtofl/Gasho 3cbef57): hub.env is read into the environment, a value set in
    /// the shell wins, and only a file that is there but unreadable is reported. The environment is a map here.
    #[test]
    fn hub_env_is_read_a_value_set_in_the_shell_wins_and_only_a_file_there_but_unreadable_is_reported() {
        let dir = std::env::temp_dir().join(format!("gasho-hub-env-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        std::fs::create_dir_all(&dir).unwrap();
        let file = dir.join("hub.env");
        std::fs::write(&file, "GASHO_TEST_FROM_FILE=file\nGASHO_TEST_SET=file\n").unwrap();
        let mut env: std::collections::HashMap<String, String> =
            [("GASHO_TEST_SET".to_owned(), "shell".to_owned())].into();
        let mut said: Vec<String> = Vec::new();
        let mut load = |file: &Path, env: &mut std::collections::HashMap<String, String>| {
            read_env_file(
                file,
                |k, v| {
                    env.entry(k.to_owned()).or_insert_with(|| v.to_owned());
                },
                |s| said.push(s),
            );
        };
        load(&file, &mut env);
        assert_eq!(env["GASHO_TEST_FROM_FILE"], "file");
        assert_eq!(env["GASHO_TEST_SET"], "shell");
        load(&dir.join("none.env"), &mut env);
        load(&dir, &mut env);
        let _ = std::fs::remove_dir_all(&dir);
        assert_eq!(said.len(), 1, "{said:?}");
        assert!(
            said[0].starts_with(&format!("could not read {}: ", dir.display())),
            "{}",
            said[0]
        );

        let of = |pairs: &[(&str, &str)]| {
            let map: std::collections::HashMap<String, String> =
                pairs.iter().map(|(k, v)| ((*k).to_owned(), (*v).to_owned())).collect();
            env_file_of(move |k| map.get(k).map(Into::into))
        };
        assert_eq!(of(&[("GASHO_HUB_ENV", "off")]), None);
        assert_eq!(
            of(&[("XDG_CONFIG_HOME", "/cfg")]),
            Some(PathBuf::from("/cfg/gasho/hub.env"))
        );
        assert_eq!(
            of(&[("HOME", "/home/x")]),
            Some(PathBuf::from("/home/x/.config/gasho/hub.env"))
        );
        assert_eq!(
            of(&[("GASHO_HUB_ENV", "/etc/gasho.env")]),
            Some(PathBuf::from("/etc/gasho.env"))
        );
    }
}
