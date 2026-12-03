//! The catalog of plugins (catalog.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): catalog.json of the release
//! "catalog" of GashoPlugins (GASHO_PLUGIN_REPO), read with gh, logged in on the Gasho server's machine. Adding and
//! updating plugins from it come with the plugins' part of step 4.
use std::path::{Path, PathBuf};
use std::sync::Mutex;
use std::time::Duration;

use serde_json::{Map, Value, json};
use tokio::sync::{Mutex as AsyncMutex, broadcast};

pub const DEFAULT_PLUGIN_REPO: &str = "4rtofl/GashoPlugins";
const CATALOG_RELEASE: &str = "catalog";
/// A browser's ask reads the catalog again when it was read longer ago than this; it is read every 6 hours anyway.
pub const CATALOG_MAX_AGE_MS: i64 = 10 * 60_000;
const RETRY_AFTER_MS: i64 = 60_000;
pub const READ_EVERY: Duration = Duration::from_secs(6 * 3600);
const CATALOG_TIMEOUT: Duration = Duration::from_secs(30);
const CATALOG_MAX_BYTES: u64 = 1024 * 1024;
/// A plugin's file, at most (unpacked, it may hold 20 MB).
const MAX_DOWNLOAD_BYTES: i64 = 20 * 1024 * 1024 + 1024 * 1024;
const MAX_PLUGINS: usize = 500;
const DOWNLOAD_TIMEOUT: Duration = Duration::from_secs(120);
const MAX_GENRES: usize = 50;

fn is_repo(s: &str) -> bool {
    let ok = |p: &str| !p.is_empty() && p.chars().all(|c| c.is_ascii_alphanumeric() || "_.-".contains(c));
    s.split_once('/').is_some_and(|(a, b)| ok(a) && ok(b))
}

/// `^[a-z][a-z0-9-]{1,31}$`: a plugin's id, and a genre's.
pub fn is_id(s: &str) -> bool {
    let b = s.as_bytes();
    (2..=32).contains(&b.len())
        && b[0].is_ascii_lowercase()
        && b[1..]
            .iter()
            .all(|c| c.is_ascii_lowercase() || c.is_ascii_digit() || *c == b'-')
}

/// `^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.
pub fn is_version(s: &str) -> bool {
    let (core, rest) = match s.find(['-', '+']) {
        Some(i) => (&s[..i], Some(&s[i + 1..])),
        None => (s, None),
    };
    let parts: Vec<&str> = core.split('.').collect();
    parts.len() == 3
        && parts
            .iter()
            .all(|p| !p.is_empty() && p.bytes().all(|c| c.is_ascii_digit()))
        && rest.is_none_or(|r| !r.is_empty() && r.bytes().all(|c| c.is_ascii_alphanumeric() || c == b'.' || c == b'-'))
}

/// How gh failed: what Node's execFile would have said.
#[derive(Debug)]
pub enum GhError {
    NotFound,
    TimedOut,
    Failed { message: String, stderr: String },
}

/// Runs gh (GASHO_GH_BIN) with `args`, never asking anything.
async fn gh(bin: &str, args: &[String], timeout: Duration) -> Result<(), GhError> {
    let mut command = tokio::process::Command::new(bin);
    command
        .args(args)
        .env("GH_PROMPT_DISABLED", "1")
        .env("GH_NO_UPDATE_NOTIFIER", "1")
        .env("NO_COLOR", "1")
        .stdin(std::process::Stdio::null())
        .kill_on_drop(true);
    let run = command.output();
    let out = match tokio::time::timeout(timeout, run).await {
        Err(_) => return Err(GhError::TimedOut),
        Ok(Err(e)) if e.kind() == std::io::ErrorKind::NotFound => return Err(GhError::NotFound),
        Ok(Err(e)) => {
            return Err(GhError::Failed {
                message: e.to_string(),
                stderr: String::new(),
            });
        }
        Ok(Ok(out)) => out,
    };
    if out.status.success() {
        return Ok(());
    }
    let stderr = String::from_utf8_lossy(&out.stderr).into_owned();
    let command = std::iter::once(bin.to_owned())
        .chain(args.iter().cloned())
        .collect::<Vec<_>>()
        .join(" ");
    Err(GhError::Failed {
        message: format!("Command failed: {command}\n{stderr}"),
        stderr,
    })
}

/// What went wrong with gh, in words for the plugins screen.
pub fn gh_problem(e: &GhError) -> String {
    let said = match e {
        GhError::NotFound => return "gh が見つかりません。Gasho サーバーのマシンに GitHub CLI を入れて、ログインしてください（GASHO_GH_BIN）。".into(),
        GhError::TimedOut => return "gh が時間内に終わりませんでした。".into(),
        GhError::Failed { message, stderr } => {
            let s = stderr.trim();
            if s.is_empty() { message.clone() } else { s.to_owned() }
        }
    };
    let lower = said.to_lowercase();
    if lower.contains("release not found") {
        return "リリースが見つかりません。".into();
    }
    if lower.contains("no asset to download")
        || lower.contains("no assets to download")
        || lower.contains("no asset match")
        || lower.contains("no assets match")
    {
        return "リリースにファイルがありません。".into();
    }
    if lower.contains("gh auth login") || lower.contains("not logged in") || lower.contains("authentication") {
        return "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。".into();
    }
    said.split('\n')
        .rfind(|l| !l.is_empty())
        .map_or_else(|| "gh が失敗しました。".into(), |l| l.chars().take(300).collect())
}

/// A folder of its own under the temporary folder, as mkdtemp makes it ("<prefix>XXXXXX").
fn mkdtemp(prefix: &str) -> std::io::Result<PathBuf> {
    use rand::Rng;
    const CHARS: &[u8] = b"ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789";
    for _ in 0..100 {
        let mut rng = rand::rng();
        let tail: String = (0..6)
            .map(|_| CHARS[rng.random_range(0..CHARS.len())] as char)
            .collect();
        let dir = std::env::temp_dir().join(format!("{prefix}{tail}"));
        match std::fs::create_dir(&dir) {
            Ok(()) => return Ok(dir),
            Err(e) if e.kind() == std::io::ErrorKind::AlreadyExists => {}
            Err(e) => return Err(e),
        }
    }
    Err(std::io::Error::other("cannot make a temporary folder"))
}

/// Puts a plugin's release in the plugins folder, in place of the one there (made aside, then swapped), once its files
/// pass the checks and are what the catalog says: its manifest.
pub fn install_release(plugins_dir: &Path, entry: &Value, tgz: &[u8]) -> Result<Value, String> {
    use rand::Rng;
    let s = |k: &str| entry.get(k).and_then(Value::as_str).unwrap_or_default();
    let archive = crate::tar::read_tgz(
        tgz,
        &crate::tar::Limits {
            max_bytes: crate::plugins::MAX_BYTES,
            max_files: crate::plugins::MAX_FILES,
        },
    )?;
    std::fs::create_dir_all(plugins_dir).map_err(|e| e.to_string())?;
    // Made inside the plugins folder (on the same disk, for the swap); the registry leaves out names starting with ".".
    let made = plugins_dir.join(format!(
        ".{}-new-{}",
        s("id"),
        hex::encode(rand::rng().random::<[u8; 4]>())
    ));
    let result = (|| {
        use std::os::unix::fs::PermissionsExt;
        std::fs::create_dir(&made).map_err(|e| e.to_string())?;
        for d in &archive.dirs {
            std::fs::create_dir_all(made.join(d)).map_err(|e| e.to_string())?;
        }
        for (rel, data) in &archive.files {
            let to = made.join(rel);
            if let Some(parent) = to.parent() {
                std::fs::create_dir_all(parent).map_err(|e| e.to_string())?;
            }
            std::fs::write(&to, data).map_err(|e| e.to_string())?;
            let _ = std::fs::set_permissions(&to, std::fs::Permissions::from_mode(0o644));
        }
        let read = crate::plugins::read_plugin_folder(&made, None)?;
        let m = |k: &str| {
            read.manifest
                .get(k)
                .and_then(Value::as_str)
                .unwrap_or_default()
                .to_owned()
        };
        if m("id") != s("id") {
            return Err(format!("中身の id（{}）がカタログ（{}）と違います。", m("id"), s("id")));
        }
        if m("version") != s("version") {
            return Err(format!(
                "中身の版（{}）がカタログ（{}）と違います。",
                m("version"),
                s("version")
            ));
        }
        crate::plugins::swap_plugin_folder(plugins_dir, s("id"), &made).map_err(|e| e.to_string())?;
        Ok(read.manifest)
    })();
    if result.is_err() {
        let _ = std::fs::remove_dir_all(&made);
    }
    result
}

/// Fetches one file of a release, to memory.
pub async fn download(
    bin: &str,
    repo: &str,
    release: &str,
    file: &str,
    timeout: Duration,
    max_bytes: u64,
) -> Result<Vec<u8>, String> {
    let dir = mkdtemp("gasho-catalog-").map_err(|e| e.to_string())?;
    let result = async {
        let out = dir.join("download");
        let args: Vec<String> = [
            "release",
            "download",
            release,
            "--repo",
            repo,
            "--pattern",
            file,
            "--output",
        ]
        .iter()
        .map(|s| (*s).to_owned())
        .chain(std::iter::once(out.display().to_string()))
        .collect();
        gh(bin, &args, timeout).await.map_err(|e| gh_problem(&e))?;
        let meta = tokio::fs::metadata(&out).await.ok().filter(std::fs::Metadata::is_file);
        let Some(meta) = meta else {
            return Err(format!("リリース {release} に {file} がありません。"));
        };
        if meta.len() > max_bytes {
            return Err(format!("{file} が大きすぎます。"));
        }
        tokio::fs::read(&out).await.map_err(|e| e.to_string())
    }
    .await;
    let _ = tokio::fs::remove_dir_all(&dir).await;
    result
}

fn text<'a>(p: &'a Map<String, Value>, key: &str) -> Option<&'a str> {
    p.get(key).and_then(Value::as_str)
}

/// One plugin of catalog.json, or why it is left out.
fn catalog_entry(p: &Value) -> Result<Value, String> {
    let Value::Object(p) = p else {
        return Err("an entry that is not an object".into());
    };
    let shown = |v: Option<&Value>| -> String {
        let s = match v {
            None => "undefined".to_owned(),
            Some(Value::String(s)) => s.clone(),
            Some(Value::Null) => "null".to_owned(),
            Some(Value::Array(_)) => String::new(),
            Some(Value::Object(_)) => "[object Object]".to_owned(),
            Some(other) => other.to_string(),
        };
        s.chars().take(40).collect()
    };
    let Some(id) = text(p, "id").filter(|i| is_id(i)) else {
        return Err(format!("a bad id ({})", shown(p.get("id"))));
    };
    let name = text(p, "name")
        .filter(|n| !n.trim().is_empty() && n.encode_utf16().count() <= 40)
        .ok_or(format!("{id}: a bad name"))?;
    let version = text(p, "version")
        .filter(|v| is_version(v))
        .ok_or(format!("{id}: a bad version"))?;
    let api_ok = text(p, "api").is_some_and(|a| {
        a.split_once('.').is_some_and(|(x, y)| {
            !x.is_empty() && !y.is_empty() && (x.to_owned() + y).bytes().all(|c| c.is_ascii_digit())
        })
    });
    if !api_ok {
        return Err(format!("{id}: a bad api"));
    }
    let release = format!("{id}-v{version}");
    let file = format!("{id}-{version}.tgz");
    if text(p, "release") != Some(&release) || text(p, "file") != Some(&file) {
        return Err(format!("{id}: a release or file not named after its version"));
    }
    let sha = text(p, "sha256")
        .filter(|s| s.len() == 64 && s.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c)))
        .ok_or(format!("{id}: a bad sha256"))?;
    let size = p
        .get("size")
        .and_then(Value::as_f64)
        .filter(|s| s.fract() == 0.0 && *s > 0.0 && *s <= MAX_DOWNLOAD_BYTES as f64)
        .ok_or(format!("{id}: a bad size"))?;
    let mut entry = json!({
        "id": id, "name": name.trim(), "version": version, "api": text(p, "api"),
        "daemon": p.get("daemon") == Some(&Value::Bool(true)), "release": release, "file": file, "sha256": sha, "size": size as i64,
    });
    if let Some(d) = text(p, "description").map(str::trim).filter(|d| !d.is_empty()) {
        entry["description"] = Value::from(d.chars().take(300).collect::<String>());
    }
    if let Some(g) = text(p, "genre").filter(|g| is_id(g)) {
        entry["genre"] = Value::from(g);
    }
    if let Some(Value::Array(perms)) = p.get("permissions") {
        let mut named: Vec<&str> = Vec::new();
        for x in perms
            .iter()
            .filter_map(Value::as_str)
            .filter(|x| !x.is_empty() && x.encode_utf16().count() <= 40)
        {
            if !named.contains(&x) {
                named.push(x);
            }
        }
        if !named.is_empty() {
            entry["permissions"] = json!(named);
        }
    }
    Ok(entry)
}

/// Reads catalog.json: its plugins (sorted by id), genres (in its order), and what was left out.
/// What a catalog.json gives: its plugins, its genres, the repository it names, and what was left out of it.
pub type ParsedCatalog = (Vec<Value>, Vec<Value>, Option<String>, Vec<String>);

pub fn parse_catalog(raw: &Value) -> Result<ParsedCatalog, String> {
    let Some(Value::Array(list)) = raw.as_object().and_then(|o| o.get("plugins")) else {
        return Err("catalog.json の形が正しくありません。".into());
    };
    let mut plugins: Vec<Value> = Vec::new();
    let mut skipped = Vec::new();
    for p in list.iter().take(MAX_PLUGINS) {
        match catalog_entry(p) {
            Err(why) => skipped.push(why),
            Ok(e) => {
                if !plugins.iter().any(|x| x["id"] == e["id"]) {
                    plugins.push(e);
                }
            }
        }
    }
    plugins.sort_by(|a, b| a["id"].as_str().cmp(&b["id"].as_str()));
    let mut genres: Vec<Value> = Vec::new();
    if let Some(Value::Array(gs)) = raw.get("genres") {
        for g in gs.iter().take(MAX_GENRES) {
            let id = g.get("id").and_then(Value::as_str);
            match (g.as_object(), id) {
                (Some(_), Some(id)) if is_id(id) => {
                    let name = g
                        .get("name")
                        .and_then(Value::as_str)
                        .filter(|n| !n.trim().is_empty() && n.encode_utf16().count() <= 40);
                    match name {
                        None => skipped.push(format!("genre {id}: a bad name")),
                        Some(n) if !genres.iter().any(|x| x["id"] == id) => {
                            genres.push(json!({ "id": id, "name": n.trim() }))
                        }
                        Some(_) => {}
                    }
                }
                _ => {
                    let shown = if g.is_object() {
                        g.get("id").cloned().unwrap_or(Value::Null)
                    } else {
                        g.clone()
                    };
                    let s = match shown {
                        Value::String(s) => s,
                        Value::Null if g.is_object() && g.get("id").is_none() => "undefined".into(),
                        other => other.to_string(),
                    };
                    skipped.push(format!("a bad genre ({})", s.chars().take(40).collect::<String>()));
                }
            }
        }
    }
    let updated_at = raw
        .get("updatedAt")
        .and_then(Value::as_str)
        .filter(|s| !s.is_empty())
        .map(|s| s.chars().take(40).collect());
    Ok((plugins, genres, updated_at, skipped))
}

/// The catalog as last read; `changes` hears whenever it is read again, starts being read, or fails to be.
pub struct CatalogSource {
    pub repo: String,
    gh: String,
    state: Mutex<Value>,
    tried_at: Mutex<i64>,
    reading: AsyncMutex<()>,
    pub changes: broadcast::Sender<()>,
}

impl CatalogSource {
    pub fn new(repo: &str, gh: &str) -> Self {
        let state = if is_repo(repo) {
            json!({ "repo": repo, "plugins": [] })
        } else {
            json!({ "repo": repo, "plugins": [], "error": format!("GASHO_PLUGIN_REPO（{repo}）は owner/name の形で書いてください。") })
        };
        Self {
            repo: repo.to_owned(),
            gh: gh.to_owned(),
            state: Mutex::new(state),
            tried_at: Mutex::new(0),
            reading: AsyncMutex::new(()),
            changes: broadcast::channel(16).0,
        }
    }

    /// A plugin of the catalog as last read.
    pub fn find(&self, id: &str) -> Option<Value> {
        self.get().get("plugins").and_then(Value::as_array).and_then(|p| {
            p.iter()
                .find(|e| e.get("id").and_then(Value::as_str) == Some(id))
                .cloned()
        })
    }

    /// A plugin's release file, checked against the catalog: its size and SHA-256.
    pub async fn fetch(&self, entry: &Value) -> Result<Vec<u8>, String> {
        let s = |k: &str| entry.get(k).and_then(Value::as_str).unwrap_or_default();
        let data = match download(
            &self.gh,
            &self.repo,
            s("release"),
            s("file"),
            DOWNLOAD_TIMEOUT,
            MAX_DOWNLOAD_BYTES as u64,
        )
        .await
        {
            Ok(data) => data,
            Err(said) if said == "リリースが見つかりません。" => {
                return Err(format!(
                    "リリース {} が見つかりません。カタログを読み直してください。",
                    s("release")
                ));
            }
            Err(said) => return Err(said),
        };
        let size = entry.get("size").and_then(Value::as_u64);
        let sha = {
            use sha2::Digest;
            hex::encode(sha2::Sha256::digest(&data))
        };
        if size != Some(data.len() as u64) || sha != s("sha256") {
            return Err(format!(
                "{} がカタログと合いません（大きさか SHA-256 が違います）。",
                s("file")
            ));
        }
        Ok(data)
    }

    pub fn get(&self) -> Value {
        self.state
            .lock()
            .unwrap_or_else(std::sync::PoisonError::into_inner)
            .clone()
    }

    fn set(&self, next: Value) {
        *self.state.lock().unwrap_or_else(std::sync::PoisonError::into_inner) = next;
        let _ = self.changes.send(());
    }

    /// Reads it now; the scheduler reads it again every 6 hours (timers.rs).
    pub fn start(self: &std::sync::Arc<Self>) {
        let me = self.clone();
        tokio::spawn(async move { me.read(0).await });
    }

    /// Reads the catalog again, unless it was read less than `max_age_ms` ago (or, after a failure, tried less than a
    /// minute ago); a reading under way is waited for instead.
    pub async fn read(&self, max_age_ms: i64) {
        let Ok(_reading) = self.reading.try_lock() else {
            // Joins the reading under way.
            let _ = self.reading.lock().await;
            return;
        };
        if !is_repo(&self.repo) {
            return;
        }
        let failed = self.get().get("error").is_some();
        let wait = if failed {
            max_age_ms.min(RETRY_AFTER_MS)
        } else {
            max_age_ms
        };
        let now = crate::auth::now_ms();
        {
            let mut tried = self.tried_at.lock().unwrap_or_else(std::sync::PoisonError::into_inner);
            if wait > 0 && now - *tried < wait {
                return;
            }
            *tried = now;
        }
        let mut loading = self.get();
        loading["loading"] = Value::Bool(true);
        self.set(loading);
        let next = match self.fetch_catalog().await {
            Ok(v) => v,
            Err(said) => {
                let error = if said == "リリースが見つかりません。" {
                    format!("{} にカタログ（リリース catalog）がまだありません。", self.repo)
                } else {
                    said
                };
                crate::serve::log(&format!("cannot read the plugin catalog of {}: {error}", self.repo));
                let mut before = self.get();
                if let Value::Object(m) = &mut before {
                    m.remove("loading");
                    m.insert("error".into(), Value::from(error));
                }
                before
            }
        };
        self.set(next);
    }

    async fn fetch_catalog(&self) -> Result<Value, String> {
        let data = download(
            &self.gh,
            &self.repo,
            CATALOG_RELEASE,
            "catalog.json",
            CATALOG_TIMEOUT,
            CATALOG_MAX_BYTES,
        )
        .await?;
        let raw: Value =
            serde_json::from_slice(&data).map_err(|_| "catalog.json を JSON として読めません。".to_owned())?;
        let (plugins, genres, updated_at, skipped) = parse_catalog(&raw)?;
        if !skipped.is_empty() {
            crate::serve::log(&format!(
                "plugin catalog of {}: left out {}",
                self.repo,
                skipped.join("; ")
            ));
        }
        let mut next = json!({ "repo": self.repo, "checkedAt": crate::auth::now_ms(), "plugins": plugins });
        if let Some(u) = updated_at {
            next["updatedAt"] = Value::from(u);
        }
        if !genres.is_empty() {
            next["genres"] = Value::Array(genres);
        }
        Ok(next)
    }
}

/// Removes a folder made for a download, whatever is in it.
pub fn remove_dir(dir: &Path) {
    let _ = std::fs::remove_dir_all(dir);
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ids_and_versions() {
        assert!(is_id("github-review"));
        assert!(!is_id("a"));
        assert!(!is_id("Abc"));
        assert!(is_version("1.2.3"));
        assert!(is_version("1.2.3-beta.1"));
        assert!(!is_version("1.2"));
        assert!(is_repo("4rtofl/GashoPlugins"));
        assert!(!is_repo("nope"));
    }

    #[test]
    fn a_catalog_is_read_and_its_wrong_entries_left_out() {
        let sha = "a".repeat(64);
        let raw = json!({ "plugins": [
            { "id": "zen", "name": "Zen", "version": "1.0.0", "api": "1.2", "release": "zen-v1.0.0", "file": "zen-1.0.0.tgz", "sha256": sha, "size": 10, "genre": "fun" },
            { "id": "B", "name": "x" },
            { "id": "abc", "name": "A", "version": "1.0.0", "api": "1.2", "release": "abc-v1.0.0", "file": "abc-1.0.0.tgz", "sha256": sha, "size": 10, "daemon": true }
        ], "genres": [{ "id": "fun", "name": " Fun " }, 3] });
        let (plugins, genres, _, skipped) = parse_catalog(&raw).unwrap();
        assert_eq!(
            plugins.iter().map(|p| p["id"].as_str().unwrap()).collect::<Vec<_>>(),
            ["abc", "zen"]
        );
        assert_eq!(genres, vec![json!({ "id": "fun", "name": "Fun" })]);
        assert_eq!(skipped, ["a bad id (B)", "a bad genre (3)"]);
    }

    #[test]
    fn gh_problems() {
        let failed = |stderr: &str| GhError::Failed {
            message: "Command failed: gh x\n".into(),
            stderr: stderr.into(),
        };
        assert_eq!(gh_problem(&failed("")), "Command failed: gh x");
        assert_eq!(
            gh_problem(&failed("HTTP 404: release not found")),
            "リリースが見つかりません。"
        );
        assert_eq!(
            gh_problem(&failed("To get started, run: gh auth login")),
            "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。"
        );
    }

    /// The entry of catalog.test.ts's `release("1.0.0")`.
    fn good() -> Value {
        json!({ "id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.0", "daemon": true, "release": "hello-v1.0.0", "file": "hello-1.0.0.tgz", "sha256": "0123456789abcdef".repeat(4), "size": 512 })
    }

    fn with(base: &Value, extra: &Value) -> Value {
        let mut v = base.clone();
        for (k, x) in extra.as_object().unwrap() {
            v[k] = x.clone();
        }
        v
    }

    /// apps/hub/test/catalog.test.ts:173 (4rtofl/Gasho 3cbef57).
    #[test]
    fn parse_catalog_keeps_the_right_entries_and_names_the_others() {
        let good = good();
        let raw = json!({ "plugins": [
            good,
            with(&good, &json!({ "id": "x/y" })),
            with(&good, &json!({ "id": "other", "release": "evil" })),
            with(&good, &json!({ "sha256": "nope" })),
            good,
        ] });
        let (plugins, genres, _, skipped) = parse_catalog(&raw).unwrap();
        assert_eq!(plugins, [good]);
        assert!(genres.is_empty());
        assert_eq!(skipped.len(), 3);
        assert!(parse_catalog(&json!({ "nope": true })).is_err());
    }

    /// apps/hub/test/catalog.test.ts:183 (4rtofl/Gasho 3cbef57).
    #[test]
    fn parse_catalog_keeps_the_genres_in_their_order_and_a_plugins_genre_when_it_is_of_the_right_form() {
        let good = good();
        let raw = json!({
            "genres": [
                { "id": "integration", "name": " 連携 " },
                { "id": "Bad Id", "name": "x" },
                { "id": "workflow", "name": "" },
                { "id": "devtools", "name": "開発ツール" },
                { "id": "integration", "name": "again" },
                "theme",
            ],
            "plugins": [
                with(&good, &json!({ "genre": "integration" })),
                with(&good, &json!({ "id": "odd", "release": "odd-v1.0.0", "file": "odd-1.0.0.tgz", "genre": "Not An Id" })),
            ],
        });
        let (plugins, genres, _, skipped) = parse_catalog(&raw).unwrap();
        assert_eq!(
            genres,
            [
                json!({ "id": "integration", "name": "連携" }),
                json!({ "id": "devtools", "name": "開発ツール" })
            ]
        );
        assert_eq!(
            plugins
                .iter()
                .map(|p| (p["id"].as_str().unwrap(), p.get("genre").and_then(Value::as_str)))
                .collect::<Vec<_>>(),
            [("hello", Some("integration")), ("odd", None)]
        );
        assert_eq!(skipped.len(), 3);
    }
}
