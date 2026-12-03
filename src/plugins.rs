//! The plugins installed on the Gasho server (plugins.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57; docs
//! /plugins.md): one folder each in the plugins folder (GASHO_PLUGINS_DIR), a copy (`plugin add`) or a link to a folder
//! being developed (`plugin add --link`). The registry reads and checks each folder, and takes the SHA-256 of its files
//! as the plugin's version: what passed the checks is copied to a folder of that version in the cache, and served from
//! there, so that browsers never get a build that is half written, and a version they loaded keeps its files. The
//! folders are watched: a change shows up as a new version (hot reload), or, when the new files fail the checks, as an
//! error while the version before stays in use.
use std::collections::{BTreeMap, HashSet};
use std::path::{Path, PathBuf};
use std::sync::{Arc, Mutex};
use std::time::Duration;

use serde_json::{Map, Value, json};
use sha2::{Digest, Sha256};
use tokio::sync::{Mutex as AsyncMutex, broadcast};

use crate::js::{self, len};

/// The plugin API this Gasho server serves: plugins written for 1.0 … 1.PLUGIN_API_MINOR.
pub const PLUGIN_API_MAJOR: i64 = 1;
pub const PLUGIN_API_MINOR: i64 = 21;
pub const PLUGIN_API: &str = "1.21";

const PERMISSIONS: [&str; 5] = [
    "session.input",
    "session.launch",
    "session.remove",
    "worktree.remove",
    "session.notification",
];
/// The names a theme (P16) may set.
const THEME_NAMES: [&str; 47] = [
    "background",
    "foreground",
    "card",
    "card-foreground",
    "popover",
    "popover-foreground",
    "surface",
    "surface-raised",
    "surface-hover",
    "primary",
    "primary-foreground",
    "secondary",
    "secondary-foreground",
    "muted",
    "muted-foreground",
    "accent",
    "accent-foreground",
    "destructive",
    "border",
    "border-hover",
    "input",
    "ring",
    "sidebar",
    "sidebar-foreground",
    "sidebar-primary",
    "sidebar-primary-foreground",
    "sidebar-accent",
    "sidebar-accent-foreground",
    "sidebar-border",
    "sidebar-ring",
    "chart-1",
    "chart-2",
    "chart-3",
    "chart-4",
    "chart-5",
    "neutral-50",
    "neutral-100",
    "neutral-200",
    "neutral-300",
    "neutral-400",
    "neutral-500",
    "neutral-600",
    "neutral-700",
    "neutral-800",
    "neutral-900",
    "neutral-950",
    "radius",
];
/// The plugin API that brought themes.
const THEME_API_MINOR: i64 = 6;
const THEME_VALUE_MAX: usize = 64;
pub const DEFAULT_TIMEOUT_SECONDS: i64 = 15;
pub const MAX_TIMEOUT_SECONDS: f64 = 120.0;
/// A plugin's files, at most.
pub const MAX_FILES: usize = 500;
pub const MAX_BYTES: u64 = 20 * 1024 * 1024;
/// Versions kept per plugin in the cache.
const KEEP_VERSIONS: usize = 5;
/// A build writes several files in a row: the folders are read again this long after the last change.
const SETTLE: Duration = Duration::from_millis(300);

/// `^[a-z][a-z0-9-]{1,31}$`.
pub fn is_id(s: &str) -> bool {
    crate::catalog::is_id(s)
}

/// `^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.
pub fn is_plugin_version(s: &str) -> bool {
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

/// `^(\d+)\.(\d+)$`.
fn api_of(api: &str) -> Option<(i64, i64)> {
    let (a, b) = api.split_once('.')?;
    let digits = |s: &str| !s.is_empty() && s.bytes().all(|c| c.is_ascii_digit());
    (digits(a) && digits(b)).then(|| (a.parse().unwrap_or(i64::MAX), b.parse().unwrap_or(i64::MAX)))
}

/// `^[A-Za-z][\w-]{0,63}$`.
fn is_key(s: &str) -> bool {
    let b = s.as_bytes();
    !b.is_empty()
        && b.len() <= 64
        && b[0].is_ascii_alphabetic()
        && b[1..]
            .iter()
            .all(|c| c.is_ascii_alphanumeric() || *c == b'_' || *c == b'-')
}

/// Why this Gasho server cannot run a plugin written for the plugin API `api` (`None` when it can).
pub fn api_problem(api: Option<&Value>) -> Option<String> {
    let Some((major, minor)) = api.and_then(Value::as_str).and_then(api_of) else {
        return Some("api は 1.0 の形で書いてください。".into());
    };
    if major != PLUGIN_API_MAJOR || minor > PLUGIN_API_MINOR {
        return Some(format!(
            "このプラグインはプラグインの API {} が要りますが、この Gasho は {PLUGIN_API} までです。",
            api.map(js::string).unwrap_or_default()
        ));
    }
    None
}

/// Orders two plugin versions ("1.2.0", "1.2.0-beta.1").
pub fn compare_versions(a: &str, b: &str) -> std::cmp::Ordering {
    use std::cmp::Ordering;
    let parse = |v: &str| -> ([f64; 3], Option<String>) {
        let mut nums = [0f64; 3];
        let bytes = v.as_bytes();
        let mut i = 0;
        for (k, n) in nums.iter_mut().enumerate() {
            let start = i;
            while i < bytes.len() && bytes[i].is_ascii_digit() {
                i += 1;
            }
            if i == start || (k < 2 && (i >= bytes.len() || bytes[i] != b'.')) {
                return ([0.0; 3], None);
            }
            *n = v[start..i].parse().unwrap_or(f64::MAX);
            if k < 2 {
                i += 1;
            }
        }
        let pre = v[i..]
            .strip_prefix('-')
            .map(|p| {
                p.chars()
                    .take_while(|c| c.is_ascii_alphanumeric() || *c == '.' || *c == '-')
                    .collect::<String>()
            })
            .filter(|p| !p.is_empty());
        (nums, pre)
    };
    let (x, xp) = parse(a);
    let (y, yp) = parse(b);
    for i in 0..3 {
        if x[i] != y[i] {
            return x[i].partial_cmp(&y[i]).unwrap_or(Ordering::Equal);
        }
    }
    // A pre-release comes before its release.
    match (xp, yp) {
        (x, y) if x == y => Ordering::Equal,
        (None, _) => Ordering::Greater,
        (_, None) => Ordering::Less,
        (Some(x), Some(y)) => {
            if x < y {
                Ordering::Less
            } else {
                Ordering::Greater
            }
        }
    }
}

/// A file of the plugin, relative to its folder ("web.js", "assets/x.js"): never one outside it.
pub fn safe_relative(p: Option<&Value>) -> Option<String> {
    let p = p?.as_str()?;
    if p.is_empty() || len(p) > 300 || p.contains('\0') || p.contains('\\') {
        return None;
    }
    p.split('/')
        .all(|s| !s.is_empty() && s != "." && s != "..")
        .then(|| p.to_owned())
}

/// `typeof v === "string" && v.trim().length > 0 && v.length <= max`.
fn is_text(v: Option<&Value>, max: usize) -> bool {
    v.and_then(Value::as_str)
        .is_some_and(|s| !js::js_trim(s).is_empty() && len(s) <= max)
}

fn is_finite_number(v: &Value) -> bool {
    v.as_f64().is_some_and(f64::is_finite)
}

fn setting_error(key: &str, spec: &Value) -> Option<String> {
    let w = format!("settings.{key}");
    let Some(spec) = spec.as_object() else {
        return Some(format!("{w} が正しくありません。"));
    };
    if !is_text(spec.get("label"), 80) {
        return Some(format!("{w}.label を80文字までで書いてください。"));
    }
    if let Some(d) = spec.get("description")
        && !d.as_str().is_some_and(|d| len(d) <= 300)
    {
        return Some(format!("{w}.description は300文字までです。"));
    }
    let scope = spec.get("scope").and_then(Value::as_str);
    if scope != Some("browser") && scope != Some("server") {
        return Some(format!("{w}.scope は browser か server です。"));
    }
    let d = spec.get("default");
    match spec.get("type").and_then(Value::as_str) {
        Some("boolean") => (!d.is_none_or(Value::is_boolean)).then(|| format!("{w}.default は true か false です。")),
        Some("number") => {
            for k in ["default", "min", "max", "step"] {
                if spec.get(k).is_some_and(|v| !is_finite_number(v)) {
                    return Some(format!("{w}.{k} は数です。"));
                }
            }
            None
        }
        Some("string") => {
            if let Some(m) = spec.get("maxLength")
                && !m.as_f64().is_some_and(|m| m.fract() == 0.0 && m >= 1.0)
            {
                return Some(format!("{w}.maxLength は1以上の整数です。"));
            }
            (!d.is_none_or(Value::is_string)).then(|| format!("{w}.default は文字列です。"))
        }
        Some("select") => {
            let Some(options) = spec.get("options").and_then(Value::as_array).filter(|o| !o.is_empty()) else {
                return Some(format!("{w}.options に選択肢を並べてください。"));
            };
            if !options
                .iter()
                .all(|o| o.get("value").is_some_and(Value::is_string) && o.is_object() && is_text(o.get("label"), 80))
            {
                return Some(format!("{w}.options が正しくありません。"));
            }
            if let Some(d) = d
                && !options.iter().any(|o| o.get("value") == Some(d))
            {
                return Some(format!("{w}.default は options のどれかです。"));
            }
            None
        }
        _ => Some(format!("{w}.type は boolean、number、string、select のどれかです。")),
    }
}

/// What is wrong with a theme (P16) of a plugin written for the plugin API `api`.
fn theme_error(theme: &Value, api: &str) -> Option<String> {
    if api_of(api).is_none_or(|(_, minor)| minor < THEME_API_MINOR) {
        return Some(format!(
            "theme を使うには、api を 1.{THEME_API_MINOR} 以上にしてください。"
        ));
    }
    let Some(theme) = theme.as_object().filter(|t| !t.is_empty()) else {
        return Some("theme に、名前と値を1つ以上書いてください。".into());
    };
    for (key, value) in theme {
        if !THEME_NAMES.contains(&key.as_str()) {
            return Some(format!("theme に {} という名前はありません。", js::js_slice(key, 40)));
        }
        // One CSS value: it cannot end the declaration, or the rule, it is put in.
        if !is_text(Some(value), THEME_VALUE_MAX) || value.as_str().is_some_and(|v| v.contains([';', '{', '}'])) {
            return Some(format!(
                "theme.{key} は、; {{ }} を含まない{THEME_VALUE_MAX}文字までの値にしてください。"
            ));
        }
    }
    None
}

/// Checks a plugin's gasho-plugin.json: its fields, the plugin API it needs, and that the files it names are among
/// `files` (paths relative to its folder). `folder`: the name of its folder, which must be its id. The manifest, or
/// what is wrong with it.
pub fn check_manifest(raw: &Value, folder: Option<&str>, files: &HashSet<String>) -> Result<Value, String> {
    let Some(r) = raw.as_object() else {
        return Err("gasho-plugin.json が JSON のオブジェクトではありません。".into());
    };
    let id = r
        .get("id")
        .and_then(Value::as_str)
        .filter(|i| is_id(i))
        .ok_or("id は、英小文字で始まり、英小文字・数字・- からなる2〜32文字にしてください。")?;
    if let Some(folder) = folder.filter(|f| *f != id) {
        return Err(format!("フォルダーの名前（{folder}）と id（{id}）が違います。"));
    }
    if !is_text(r.get("name"), 40) {
        return Err("name を40文字までで書いてください。".into());
    }
    let version = r
        .get("version")
        .and_then(Value::as_str)
        .filter(|v| is_plugin_version(v))
        .ok_or("version は 1.2.0 の形で書いてください。")?;
    let description = r.get("description");
    if description.is_some_and(|d| !d.as_str().is_some_and(|d| len(d) <= 300)) {
        return Err("description は300文字までです。".into());
    }
    // Which genres there are is up to the catalog: any id of the right form is kept.
    let genre = r.get("genre");
    if genre.is_some_and(|g| !g.as_str().is_some_and(is_id)) {
        return Err(
            "genre は、英小文字で始まり、英小文字・数字・- からなる2〜32文字のジャンルの ID にしてください。".into(),
        );
    }
    if let Some(wrong) = api_problem(r.get("api")) {
        return Err(wrong);
    }
    let api = r.get("api").and_then(Value::as_str).unwrap_or_default();
    let mut m = Map::new();
    m.insert("id".into(), Value::from(id));
    m.insert(
        "name".into(),
        Value::from(js::js_trim(r.get("name").and_then(Value::as_str).unwrap_or_default())),
    );
    m.insert("version".into(), Value::from(version));
    m.insert("api".into(), Value::from(api));
    if let Some(d) = description
        .and_then(Value::as_str)
        .map(js::js_trim)
        .filter(|d| !d.is_empty())
    {
        m.insert("description".into(), Value::from(d));
    }
    if let Some(g) = genre {
        m.insert("genre".into(), g.clone());
    }
    let file_of = |v: Option<&Value>, what: &str| -> Result<String, String> {
        let rel = safe_relative(v).ok_or_else(|| format!("{what} のファイルの指定が正しくありません。"))?;
        if !files.contains(&rel) {
            return Err(format!("{what} のファイル（{rel}）がありません。ビルドしましたか。"));
        }
        Ok(rel)
    };
    if let Some(web) = r.get("web") {
        let web = web.as_object().ok_or("web が正しくありません。")?;
        let mut w = Map::new();
        w.insert("js".into(), Value::from(file_of(web.get("js"), "web.js")?));
        if web.contains_key("css") {
            w.insert("css".into(), Value::from(file_of(web.get("css"), "web.css")?));
        }
        m.insert("web".into(), Value::Object(w));
    }
    if let Some(daemon) = r.get("daemon") {
        let daemon = daemon.as_object().ok_or("daemon が正しくありません。")?;
        m.insert(
            "daemon".into(),
            json!({ "js": file_of(daemon.get("js"), "daemon.js")? }),
        );
    }
    if let Some(theme) = r.get("theme") {
        if let Some(wrong) = theme_error(theme, api) {
            return Err(wrong);
        }
        let t: Map<String, Value> = theme
            .as_object()
            .into_iter()
            .flatten()
            .map(|(k, v)| (k.clone(), Value::from(js::js_trim(v.as_str().unwrap_or_default()))))
            .collect();
        m.insert("theme".into(), Value::Object(t));
    }
    if !m.contains_key("web") && !m.contains_key("daemon") && !m.contains_key("theme") {
        return Err("web・daemon・theme のどれかは要ります。".into());
    }
    if let Some(methods) = r.get("methods") {
        let methods = methods.as_object().ok_or("methods が正しくありません。")?;
        let mut out = Map::new();
        for (key, spec) in methods {
            if !is_key(key) {
                return Err(format!("methods の名前（{key}）が正しくありません。"));
            }
            let kind = spec
                .get("kind")
                .and_then(Value::as_str)
                .filter(|k| spec.is_object() && (*k == "read" || *k == "write"));
            let Some(kind) = kind else {
                return Err(format!("methods.{key}.kind は read か write です。"));
            };
            let t = spec.get("timeoutSeconds");
            if t.is_some_and(|t| !t.as_f64().is_some_and(|t| t > 0.0 && t <= MAX_TIMEOUT_SECONDS)) {
                return Err(format!(
                    "methods.{key}.timeoutSeconds は {MAX_TIMEOUT_SECONDS} までの秒数です。"
                ));
            }
            // A whole number of seconds, at least 1: a manifest may say 1.5 or 0.5, and what goes to gasho-daemon is whole.
            let mut s = Map::new();
            s.insert("kind".into(), Value::from(kind));
            if let Some(t) = t.and_then(Value::as_f64) {
                s.insert("timeoutSeconds".into(), Value::from(((t + 0.5).floor() as i64).max(1)));
            }
            out.insert(key.clone(), Value::Object(s));
        }
        if !out.is_empty() && !m.contains_key("daemon") {
            return Err("methods があるのに daemon がありません。".into());
        }
        m.insert("methods".into(), Value::Object(out));
    }
    if let Some(permissions) = r.get("permissions") {
        let list = permissions
            .as_array()
            .filter(|p| p.iter().all(|x| x.as_str().is_some_and(|x| PERMISSIONS.contains(&x))));
        let Some(list) = list else {
            return Err("permissions に使えるのは session.input、session.launch、session.remove、worktree.remove、session.notification です。".into());
        };
        let mut seen: Vec<Value> = Vec::new();
        for p in list {
            if !seen.contains(p) {
                seen.push(p.clone());
            }
        }
        m.insert("permissions".into(), Value::Array(seen));
    }
    if let Some(settings) = r.get("settings") {
        let s = settings.as_object().ok_or("settings が正しくありません。")?;
        for (key, spec) in s {
            if !is_key(key) {
                return Err(format!("settings の名前（{key}）が正しくありません。"));
            }
            if let Some(wrong) = setting_error(key, spec) {
                return Err(wrong);
            }
        }
        m.insert("settings".into(), settings.clone());
    }
    Ok(Value::Object(m))
}

/// The value a setting has: `value` when it fits the spec, otherwise its default.
pub fn setting_value(spec: &Value, value: Option<&Value>) -> Option<Value> {
    if setting_problem(spec, value).is_none() {
        value.cloned()
    } else {
        spec.get("default").cloned()
    }
}

/// Why `value` does not fit a setting (`None` when it does).
pub fn setting_problem(spec: &Value, value: Option<&Value>) -> Option<String> {
    let n = |k: &str| spec.get(k).and_then(Value::as_f64);
    match spec.get("type").and_then(Value::as_str) {
        Some("boolean") => (!value.is_some_and(Value::is_boolean)).then(|| "true か false を選んでください。".into()),
        Some("number") => {
            let Some(v) = value.and_then(Value::as_f64) else {
                return Some("数を入れてください。".into());
            };
            if n("min").is_some_and(|m| v < m) {
                return Some(format!(
                    "{} 以上にしてください。",
                    js::number(n("min").unwrap_or_default())
                ));
            }
            if n("max").is_some_and(|m| v > m) {
                return Some(format!(
                    "{} 以下にしてください。",
                    js::number(n("max").unwrap_or_default())
                ));
            }
            None
        }
        Some("string") => {
            let Some(v) = value.and_then(Value::as_str) else {
                return Some("文字を入れてください。".into());
            };
            let max = n("maxLength").unwrap_or(10_000.0);
            ((len(v) as f64) > max).then(|| format!("{}文字までです。", js::number(max)))
        }
        Some("select") => {
            let ok = spec
                .get("options")
                .and_then(Value::as_array)
                .is_some_and(|o| o.iter().any(|o| o.get("value").is_some() && o.get("value") == value));
            (!ok).then(|| "選択肢から選んでください。".into())
        }
        _ => None,
    }
}

/// A version of a plugin that passed the checks.
#[derive(Clone, Debug, PartialEq)]
pub struct Revision {
    /// The first 16 hex digits of the SHA-256 of its files.
    pub hash: String,
    pub manifest: Value,
    /// Its copy in the cache.
    pub dir: PathBuf,
}

/// A plugin folder, as the registry last read it.
#[derive(Clone, Debug, PartialEq)]
pub struct Entry {
    pub id: String,
    /// A link to a folder being developed.
    pub dev: bool,
    /// The version in use: none when no version of it passed the checks.
    pub revision: Option<Revision>,
    /// Why the folder (or its newest files) cannot be used.
    pub error: Option<String>,
}

fn mtime_ms(m: &std::fs::Metadata) -> f64 {
    m.modified()
        .ok()
        .and_then(|t| t.duration_since(std::time::UNIX_EPOCH).ok())
        .map_or(0.0, |d| d.as_secs_f64() * 1000.0)
}

/// The files of a folder, relative to it, sorted; links inside it are left out.
fn files_of(root: &Path) -> Result<Vec<(String, u64)>, String> {
    let mut out = Vec::new();
    let mut bytes = 0u64;
    fn walk(dir: &Path, prefix: &str, out: &mut Vec<(String, u64)>, bytes: &mut u64) -> Result<(), String> {
        let mut list: Vec<std::fs::DirEntry> = std::fs::read_dir(dir)
            .map_err(|e| crate::js::node_error(&e, "scandir", dir))?
            .filter_map(Result::ok)
            .collect();
        list.sort_by_key(std::fs::DirEntry::file_name);
        for d in list {
            let name = d.file_name().to_string_lossy().into_owned();
            let rel = if prefix.is_empty() {
                name
            } else {
                format!("{prefix}/{name}")
            };
            let t = d.file_type().map_err(|e| e.to_string())?;
            if t.is_dir() {
                walk(&d.path(), &rel, out, bytes)?;
            } else if t.is_file() {
                let size = std::fs::metadata(d.path())
                    .map_err(|e| crate::js::node_error(&e, "stat", &d.path()))?
                    .len();
                *bytes += size;
                out.push((rel, size));
                if out.len() > MAX_FILES {
                    return Err(format!("ファイルが多すぎます（{MAX_FILES}個まで）。"));
                }
                if *bytes > MAX_BYTES {
                    return Err(format!(
                        "ファイルが大きすぎます（合わせて {}MB まで）。",
                        MAX_BYTES / 1024 / 1024
                    ));
                }
            }
        }
        Ok(())
    }
    walk(root, "", &mut out, &mut bytes)?;
    out.sort_by(|a, b| a.0.cmp(&b.0));
    Ok(out)
}

/// Whether a plugin folder being developed is in the middle of a build: the SDK's build takes its gasho-plugin.json
/// away first and writes it again last, so while it is missing or older than another file, the build is not done.
pub fn building(folder: &Path) -> bool {
    let Ok(manifest) = std::fs::metadata(folder.join("gasho-plugin.json")).map(|m| mtime_ms(&m)) else {
        return true;
    };
    fn walk(dir: &Path, manifest: f64) -> bool {
        let Ok(list) = std::fs::read_dir(dir) else { return false };
        for d in list.filter_map(Result::ok) {
            let Ok(t) = d.file_type() else { continue };
            if t.is_dir() {
                if walk(&d.path(), manifest) {
                    return true;
                }
            } else if t.is_file() && d.metadata().is_ok_and(|m| mtime_ms(&m) > manifest + 1.0) {
                return true;
            }
        }
        false
    }
    walk(folder, manifest)
}

/// What a plugin folder holds when it passed the checks.
pub struct Read {
    pub manifest: Value,
    pub hash: String,
    pub files: Vec<(String, Vec<u8>)>,
}

/// Reads and checks a plugin folder: its manifest, and its files with their hash.
pub fn read_plugin_folder(folder: &Path, name: Option<&str>) -> Result<Read, String> {
    let list = files_of(folder)?;
    // A file listed may be gone when it is read (the folder is replaced meanwhile); the change is read again.
    let files: Vec<(String, Vec<u8>)> = list
        .iter()
        .map(|(rel, _)| {
            let file = folder.join(rel);
            std::fs::read(&file)
                .map(|d| (rel.clone(), d))
                .map_err(|e| crate::js::node_error(&e, "open", &file))
        })
        .collect::<Result<_, _>>()?;
    let rels: HashSet<String> = list.into_iter().map(|(r, _)| r).collect();
    let Some((_, manifest)) = files.iter().find(|(r, _)| r == "gasho-plugin.json") else {
        return Err("gasho-plugin.json がありません。".into());
    };
    let raw: Value =
        serde_json::from_slice(manifest).map_err(|_| "gasho-plugin.json を JSON として読めません。".to_owned())?;
    let manifest = check_manifest(&raw, name, &rels)?;
    let mut h = Sha256::new();
    for (rel, data) in &files {
        h.update(rel.as_bytes());
        h.update([0]);
        h.update(data.len().to_string().as_bytes());
        h.update([0]);
        h.update(data);
    }
    let hash = hex::encode(h.finalize())[..16].to_owned();
    Ok(Read { manifest, hash, files })
}

/// Puts a plugin's folder made aside (`made`, inside the plugins folder) in place of the plugin `id`, so that the Gasho
/// server never reads a half-written plugin: the old folder (or link) is moved away first and removed after.
pub fn swap_plugin_folder(plugins_dir: &Path, id: &str, made: &Path) -> std::io::Result<()> {
    use rand::Rng;
    let target = plugins_dir.join(id);
    let old = plugins_dir.join(format!(".{id}-old-{}", hex::encode(rand::rng().random::<[u8; 4]>())));
    let had = std::fs::symlink_metadata(&target).is_ok();
    if had {
        std::fs::rename(&target, &old)?;
    }
    if let Err(e) = std::fs::rename(made, &target) {
        if had {
            let _ = std::fs::rename(&old, &target);
        }
        return Err(e);
    }
    if had {
        let _ = std::fs::remove_dir_all(&old).or_else(|_| std::fs::remove_file(&old));
    }
    Ok(())
}

/// Removes a plugin's folder, or only the link for one being developed; false when there is none.
pub fn remove_plugin_folder(plugins_dir: &Path, id: &str) -> std::io::Result<bool> {
    if id.is_empty() || id.contains('/') || id.contains('\\') || id.starts_with('.') {
        return Ok(false);
    }
    let target = plugins_dir.join(id);
    let Ok(st) = std::fs::symlink_metadata(&target) else {
        return Ok(false);
    };
    if st.file_type().is_symlink() || st.is_file() {
        std::fs::remove_file(&target)?;
    } else {
        std::fs::remove_dir_all(&target)?;
    }
    Ok(true)
}

static REGISTRY: std::sync::OnceLock<Arc<Registry>> = std::sync::OnceLock::new();

/// The registry the Gasho server serves (set as it starts).
pub fn registry() -> Option<&'static Arc<Registry>> {
    REGISTRY.get()
}

pub fn set_registry(r: Arc<Registry>) {
    let _ = REGISTRY.set(r);
}

fn is_hash(s: &str) -> bool {
    s.len() == 16 && s.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
}

/// The plugins installed; `changes` hears whenever one is added, removed, gets a new version, or gets or loses an error.
pub struct Registry {
    pub dir: PathBuf,
    pub cache_dir: PathBuf,
    plugins: Mutex<BTreeMap<String, Entry>>,
    scanning: AsyncMutex<()>,
    pub changes: broadcast::Sender<()>,
    generation: std::sync::atomic::AtomicU64,
    settle: Mutex<Option<tokio::sync::mpsc::UnboundedSender<Duration>>>,
    watcher: Mutex<Option<notify::RecommendedWatcher>>,
    watched: Mutex<HashSet<PathBuf>>,
    log: bool,
}

impl Registry {
    pub fn new(dir: PathBuf, cache_dir: PathBuf) -> Arc<Self> {
        Arc::new(Self {
            dir,
            cache_dir,
            plugins: Mutex::new(BTreeMap::new()),
            scanning: AsyncMutex::new(()),
            changes: broadcast::channel(64).0,
            generation: std::sync::atomic::AtomicU64::new(0),
            settle: Mutex::new(None),
            watcher: Mutex::new(None),
            watched: Mutex::new(HashSet::new()),
            log: true,
        })
    }

    /// For the command line: reads without logging.
    pub fn quiet(dir: PathBuf, cache_dir: PathBuf) -> Self {
        Self {
            dir,
            cache_dir,
            plugins: Mutex::new(BTreeMap::new()),
            scanning: AsyncMutex::new(()),
            changes: broadcast::channel(1).0,
            generation: std::sync::atomic::AtomicU64::new(0),
            settle: Mutex::new(None),
            watcher: Mutex::new(None),
            watched: Mutex::new(HashSet::new()),
            log: false,
        }
    }

    fn lock<T>(m: &Mutex<T>) -> std::sync::MutexGuard<'_, T> {
        m.lock().unwrap_or_else(std::sync::PoisonError::into_inner)
    }

    /// How many times what it read changed.
    pub fn generation(&self) -> u64 {
        self.generation.load(std::sync::atomic::Ordering::SeqCst)
    }

    /// The plugins, by id.
    pub fn entries(&self) -> Vec<Entry> {
        Self::lock(&self.plugins).values().cloned().collect()
    }

    pub fn get(&self, id: &str) -> Option<Entry> {
        Self::lock(&self.plugins).get(id).cloned()
    }

    /// Reads every plugin folder again (once at a time; a call meanwhile waits for it and reads again).
    pub async fn scan(&self) {
        let _scanning = self.scanning.lock().await;
        let dir = self.dir.clone();
        let cache = self.cache_dir.clone();
        let before = Self::lock(&self.plugins).clone();
        let (next, folders, again) = tokio::task::spawn_blocking(move || scan_once(&dir, &cache, &before))
            .await
            .unwrap_or_default();
        self.watch(&folders);
        if again {
            self.later(Duration::from_secs(2));
        }
        let changed = {
            let mut plugins = Self::lock(&self.plugins);
            // A plugin that is gone (removed) leaves no copies behind.
            for id in plugins.keys() {
                if !next.contains_key(id) && is_id(id) {
                    let _ = std::fs::remove_dir_all(self.cache_dir.join(id));
                }
            }
            let changed = *plugins != next;
            *plugins = next.clone();
            if changed {
                self.generation.fetch_add(1, std::sync::atomic::Ordering::SeqCst);
            }
            changed
        };
        if changed {
            if self.log {
                for e in next.values() {
                    if let Some(error) = &e.error {
                        crate::serve::log(&format!("plugin {}: {error}", e.id));
                    } else if let Some(r) = &e.revision {
                        let version = r.manifest.get("version").and_then(Value::as_str).unwrap_or_default();
                        crate::serve::log(&format!(
                            "plugin {} {version} ({}){}",
                            e.id,
                            r.hash,
                            if e.dev { " [dev]" } else { "" }
                        ));
                    }
                }
            }
            let _ = self.changes.send(());
        }
    }

    /// Reads the folders now and whenever they change.
    pub async fn start(self: &Arc<Self>) {
        let _ = std::fs::create_dir_all(&self.dir);
        let (tx, mut rx) = tokio::sync::mpsc::unbounded_channel::<Duration>();
        *Self::lock(&self.settle) = Some(tx.clone());
        let events = tx.clone();
        match notify::recommended_watcher(move |_: notify::Result<notify::Event>| {
            let _ = events.send(SETTLE);
        }) {
            Ok(w) => *Self::lock(&self.watcher) = Some(w),
            Err(e) => crate::serve::log(&format!("cannot watch {}: {e}", self.dir.display())),
        }
        self.scan().await;
        let me = Arc::downgrade(self);
        tokio::spawn(async move {
            // Reads again once the changes stop for a while.
            while let Some(mut wait) = rx.recv().await {
                loop {
                    match tokio::time::timeout(wait, rx.recv()).await {
                        Ok(Some(w)) => wait = w,
                        Ok(None) => return,
                        Err(_) => break,
                    }
                }
                let Some(me) = me.upgrade() else { return };
                me.scan().await;
            }
        });
    }

    fn later(&self, wait: Duration) {
        if let Some(tx) = Self::lock(&self.settle).as_ref() {
            let _ = tx.send(wait);
        }
    }

    /// Watches the plugins folder, and the folders the links point at (with their parents: a build may make the folder
    /// anew).
    fn watch(&self, folders: &[PathBuf]) {
        use notify::Watcher;
        let mut guard = Self::lock(&self.watcher);
        let Some(watcher) = guard.as_mut() else { return };
        let mut want: HashSet<PathBuf> = folders.iter().cloned().collect();
        want.insert(self.dir.clone());
        let mut watched = Self::lock(&self.watched);
        for gone in watched.difference(&want).cloned().collect::<Vec<_>>() {
            let _ = watcher.unwatch(&gone);
            watched.remove(&gone);
        }
        for p in want {
            if watched.contains(&p) {
                continue;
            }
            let mode = if p == self.dir {
                notify::RecursiveMode::NonRecursive
            } else {
                notify::RecursiveMode::Recursive
            };
            match watcher.watch(&p, mode) {
                Ok(()) => {
                    watched.insert(p);
                }
                Err(e) => {
                    if self.log {
                        crate::serve::log(&format!("cannot watch {}: {e}", p.display()));
                    }
                }
            }
        }
    }

    /// A file of a version of a plugin, to serve: `None` when there is no such file.
    pub fn file_path(&self, id: &str, hash: &str, rel: &str) -> Option<PathBuf> {
        if !is_id(id) || !is_hash(hash) {
            return None;
        }
        let safe = safe_relative(Some(&Value::from(rel)))?;
        let file = self.cache_dir.join(id).join(hash).join(safe);
        std::fs::metadata(&file)
            .ok()
            .filter(std::fs::Metadata::is_file)
            .map(|_| file)
    }

    /// The daemon part of a version of a plugin (still in the cache), for gasho-daemon.
    pub fn daemon_code(&self, id: &str, hash: &str) -> Option<String> {
        let entry = self.get(id);
        let rel = match entry.and_then(|e| e.revision).filter(|r| r.hash == hash) {
            Some(r) => r
                .manifest
                .get("daemon")
                .and_then(|d| d.get("js"))
                .and_then(Value::as_str)
                .map(str::to_owned),
            None => {
                let file = self.file_path(id, hash, "gasho-plugin.json")?;
                let m: Value = serde_json::from_slice(&std::fs::read(file).ok()?).ok()?;
                m.get("daemon")
                    .and_then(|d| d.get("js"))
                    .and_then(Value::as_str)
                    .map(str::to_owned)
            }
        }?;
        std::fs::read_to_string(self.file_path(id, hash, &rel)?).ok()
    }
}

/// Reads the folders: the plugins, the folders to watch, and whether a build is to be waited for.
fn scan_once(
    dir: &Path,
    cache_dir: &Path,
    before: &BTreeMap<String, Entry>,
) -> (BTreeMap<String, Entry>, Vec<PathBuf>, bool) {
    let mut names: Vec<String> = std::fs::read_dir(dir)
        .map(|r| {
            r.filter_map(Result::ok)
                .map(|d| d.file_name().to_string_lossy().into_owned())
                .filter(|n| !n.starts_with('.'))
                .collect()
        })
        .unwrap_or_default();
    names.sort();
    let mut next = BTreeMap::new();
    let mut folders = Vec::new();
    let mut again = false;
    for name in names {
        let folder = dir.join(&name);
        let dev = std::fs::symlink_metadata(&folder).is_ok_and(|m| m.file_type().is_symlink());
        let real = match std::fs::canonicalize(&folder) {
            Ok(real) if std::fs::metadata(&real).is_ok_and(|m| m.is_dir()) => real,
            Ok(_) => continue,
            Err(_) => {
                // A broken link: shown, so that it can be removed.
                next.insert(
                    name.clone(),
                    Entry {
                        id: name,
                        dev: true,
                        revision: None,
                        error: Some("リンク先のフォルダーがありません。".into()),
                    },
                );
                continue;
            }
        };
        if dev {
            folders.push(real.clone());
            if let Some(parent) = real.parent() {
                folders.push(parent.to_path_buf());
            }
        } else {
            folders.push(folder.clone());
        }
        let id = is_id(&name).then(|| name.clone());
        let prior = before.get(&name);
        // A plugin being developed, in the middle of a build: the version in use stays, and the end of the build is
        // awaited.
        if dev && prior.is_some() && building(&real) {
            next.insert(name.clone(), prior.cloned().expect("checked above"));
            again = true;
            continue;
        }
        let read = match read_plugin_folder(&real, Some(&name)) {
            Ok(read) => read,
            Err(error) => {
                // The version in use stays, with the error of the newer files.
                let entry = match prior.and_then(|p| p.revision.clone()) {
                    Some(revision) => Entry {
                        id: name.clone(),
                        dev,
                        revision: Some(revision),
                        error: Some(format!("新しい版に問題があります：{error}")),
                    },
                    None => Entry {
                        id: name.clone(),
                        dev,
                        revision: None,
                        error: Some(error),
                    },
                };
                next.insert(name, entry);
                continue;
            }
        };
        let Some(id) = id else { continue };
        match keep(cache_dir, &id, &read.hash, &read.files) {
            Ok(dir) => {
                next.insert(
                    id.clone(),
                    Entry {
                        id,
                        dev,
                        revision: Some(Revision {
                            hash: read.hash,
                            manifest: read.manifest,
                            dir,
                        }),
                        error: None,
                    },
                );
            }
            Err(e) => {
                let revision = prior.and_then(|p| p.revision.clone());
                next.insert(
                    id.clone(),
                    Entry {
                        id,
                        dev,
                        revision,
                        error: Some(format!("プラグインを用意できません：{e}")),
                    },
                );
            }
        }
    }
    (next, folders, again)
}

/// Copies a version into the cache (once), and drops the oldest ones beyond KEEP_VERSIONS.
fn keep(cache_dir: &Path, id: &str, hash: &str, files: &[(String, Vec<u8>)]) -> std::io::Result<PathBuf> {
    let base = cache_dir.join(id);
    let dir = base.join(hash);
    if !dir.exists() {
        let tmp = base.join(format!(".{hash}-{}-{}", std::process::id(), crate::auth::now_ms()));
        let written = (|| {
            for (rel, data) in files {
                let file = tmp.join(rel);
                if let Some(parent) = file.parent() {
                    std::fs::create_dir_all(parent)?;
                }
                std::fs::write(file, data)?;
            }
            std::fs::rename(&tmp, &dir)
        })();
        if let Err(e) = written {
            let _ = std::fs::remove_dir_all(&tmp);
            if !dir.exists() {
                return Err(e);
            }
        }
    }
    let now = std::time::SystemTime::now();
    if let Ok(f) = std::fs::File::open(&dir) {
        let _ = f.set_times(std::fs::FileTimes::new().set_accessed(now).set_modified(now));
    }
    let mut versions: Vec<(String, f64)> = std::fs::read_dir(&base)?
        .filter_map(Result::ok)
        .map(|d| d.file_name().to_string_lossy().into_owned())
        .filter(|n| is_hash(n))
        .map(|n| {
            let at = std::fs::metadata(base.join(&n)).map(|m| mtime_ms(&m)).unwrap_or(0.0);
            (n, at)
        })
        .collect();
    versions.sort_by(|a, b| b.1.partial_cmp(&a.1).unwrap_or(std::cmp::Ordering::Equal));
    for (old, _) in versions.into_iter().skip(KEEP_VERSIONS) {
        if old != hash {
            let _ = std::fs::remove_dir_all(base.join(old));
        }
    }
    Ok(dir)
}

#[cfg(test)]
mod tests {
    use super::*;
    use std::cmp::Ordering;

    #[test]
    fn versions_are_ordered() {
        assert_eq!(compare_versions("1.2.0", "1.10.0"), Ordering::Less);
        assert_eq!(compare_versions("1.2.0-beta.1", "1.2.0"), Ordering::Less);
        assert_eq!(compare_versions("1.2.0", "1.2.0"), Ordering::Equal);
        assert_eq!(compare_versions("1.2.0-a", "1.2.0-b"), Ordering::Less);
        assert!(is_plugin_version("1.2.0-beta.1"));
        assert!(!is_plugin_version("1.2"));
    }

    #[test]
    fn a_manifest_is_checked() {
        let files: HashSet<String> = ["web.js".to_owned(), "gasho-plugin.json".to_owned()].into();
        let ok = check_manifest(
            &json!({ "id": "hello", "name": " Hello ", "version": "1.0.0", "api": "1.0", "web": { "js": "web.js" }, "methods": { "x": { "kind": "read", "timeoutSeconds": 1.5 } } }),
            Some("hello"),
            &files,
        );
        assert_eq!(
            ok.as_ref().err(),
            Some(&"methods があるのに daemon がありません。".to_owned())
        );
        let ok = check_manifest(
            &json!({ "id": "hello", "name": " Hello ", "version": "1.0.0", "api": "1.0", "web": { "js": "web.js" } }),
            Some("hello"),
            &files,
        )
        .unwrap();
        assert_eq!(
            ok,
            json!({ "id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.0", "web": { "js": "web.js" } })
        );
        assert_eq!(
            check_manifest(
                &json!({ "id": "hello", "name": "x", "version": "1.0.0", "api": "1.99", "web": { "js": "web.js" } }),
                None,
                &files
            )
            .err()
            .unwrap(),
            "このプラグインはプラグインの API 1.99 が要りますが、この Gasho は 1.21 までです。"
        );
        assert_eq!(
            setting_problem(&json!({ "type": "number", "min": 1 }), Some(&json!(0))).unwrap(),
            "1 以上にしてください。"
        );
    }

    /// apps/hub/test/catalog.test.ts:111 (4rtofl/Gasho 3cbef57).
    #[test]
    fn compare_versions_orders_plugin_versions() {
        assert_eq!(compare_versions("1.2.0", "1.10.0"), Ordering::Less);
        assert_eq!(compare_versions("2.0.0", "1.99.99"), Ordering::Greater);
        assert_eq!(compare_versions("1.0.0", "1.0.0"), Ordering::Equal);
        assert_eq!(compare_versions("1.0.0-beta.1", "1.0.0"), Ordering::Less);
    }

    /// apps/hub/test/plugins.test.ts:109 (4rtofl/Gasho 3cbef57).
    #[test]
    fn setting_problem_checks_values_against_their_settings() {
        let n = json!({ "type": "number", "scope": "server", "label": "n", "min": 0, "max": 10 });
        assert_eq!(setting_problem(&n, Some(&json!(5))), None);
        assert!(setting_problem(&n, Some(&json!(11))).unwrap().contains("10 以下"));
        assert!(setting_problem(&n, Some(&json!("5"))).unwrap().contains('数'));
        let s =
            json!({ "type": "select", "scope": "server", "label": "s", "options": [{ "value": "a", "label": "A" }] });
        assert_eq!(setting_problem(&s, Some(&json!("a"))), None);
        assert!(setting_problem(&s, Some(&json!("b"))).is_some());
    }

    /// plugins.test.ts's manifest.
    fn manifest() -> Value {
        json!({
            "id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.2",
            "web": { "js": "web.js", "css": "web.css" },
            "daemon": { "js": "daemon.js" },
            "methods": { "greet": { "kind": "read" }, "save": { "kind": "write", "timeoutSeconds": 30 } },
            "settings": {
                "interval": { "type": "number", "scope": "server", "label": "間隔", "default": 60, "min": 0, "max": 3600 },
                "compact": { "type": "boolean", "scope": "browser", "label": "詰めて出す" },
            },
        })
    }

    fn with(base: &Value, extra: &Value) -> Value {
        let mut v = base.clone();
        for (k, x) in extra.as_object().unwrap() {
            if x.is_null() {
                v.as_object_mut().unwrap().remove(k);
            } else {
                v[k] = x.clone();
            }
        }
        v
    }

    fn files(names: &[&str]) -> HashSet<String> {
        names.iter().map(|n| (*n).to_owned()).collect()
    }

    /// apps/hub/test/plugins.test.ts:55 (4rtofl/Gasho 3cbef57). `undefined` in the TypeScript test is `null` here: the
    /// key is left out.
    #[test]
    fn check_manifest_takes_a_good_manifest_and_says_what_is_wrong_with_a_bad_one() {
        let all = files(&["gasho-plugin.json", "web.js", "web.css", "daemon.js"]);
        let ok = check_manifest(&manifest(), Some("hello"), &all).unwrap();
        assert_eq!(ok["methods"]["save"]["timeoutSeconds"], json!(30));
        // A number of seconds with a fraction is still taken, as a whole number of at least 1.
        for (t, whole) in [(1.005, 1), (2.5, 3), (0.4, 1), (119.6, 120), (120.0, 120)] {
            let m = with(
                &manifest(),
                &json!({ "methods": { "save": { "kind": "write", "timeoutSeconds": t } } }),
            );
            let r = check_manifest(&m, Some("hello"), &all).unwrap();
            assert_eq!(r["methods"]["save"]["timeoutSeconds"], json!(whole), "{t}");
        }
        assert_eq!(ok.get("genre"), None);
        // A genre is kept whatever its id, as long as it is of the right form: which genres there are is up to the
        // catalog.
        let g = check_manifest(&with(&manifest(), &json!({ "genre": "devtools" })), Some("hello"), &all).unwrap();
        assert_eq!(g["genre"], json!("devtools"));
        let bad = |m: Value, folder: &str, f: &HashSet<String>| {
            check_manifest(&with(&manifest(), &m), Some(folder), f)
                .err()
                .unwrap_or_default()
        };
        let says = |said: String, part: &str| assert!(said.contains(part), "{said:?} should say {part:?}");
        says(bad(json!({ "id": "Hello" }), "hello", &all), "id");
        says(bad(json!({}), "other", &all), "フォルダーの名前");
        says(bad(json!({ "api": "2.0" }), "hello", &all), "API 2.0");
        says(bad(json!({ "api": "1.23" }), "hello", &all), "API 1.23");
        says(
            bad(json!({ "api": "1.22" }), "hello", &all),
            "この Gasho は 1.21 までです",
        );
        says(bad(json!({ "version": "1" }), "hello", &all), "version");
        says(bad(json!({ "genre": "Dev Tools" }), "hello", &all), "genre");
        says(bad(json!({ "genre": ["devtools"] }), "hello", &all), "genre");
        says(bad(json!({ "web": { "js": "../x.js" } }), "hello", &all), "web.js");
        says(
            bad(json!({}), "hello", &files(&["gasho-plugin.json", "web.js", "web.css"])),
            "daemon.js のファイル（daemon.js）がありません",
        );
        says(
            bad(json!({ "web": null, "daemon": null }), "hello", &all),
            "web・daemon・theme",
        );
        says(
            bad(json!({ "methods": { "go": { "kind": "maybe" } } }), "hello", &all),
            "kind",
        );
        says(bad(json!({ "permissions": ["root"] }), "hello", &all), "permissions");
        says(
            bad(
                json!({ "settings": { "x": { "type": "select", "scope": "server", "label": "x", "options": [] } } }),
                "hello",
                &all,
            ),
            "options",
        );

        // A theme alone is a plugin (API 1.6). Only Gasho's names, and values that stay one CSS value.
        let theme = json!({ "id": "hello", "name": "Hello", "version": "1.0.0", "api": "1.6", "theme": { "background": " #10141c ", "neutral-950": "oklch(0.2 0 0)" } });
        let only_manifest = files(&["gasho-plugin.json"]);
        let t = check_manifest(&theme, Some("hello"), &only_manifest).unwrap();
        assert_eq!(
            t["theme"],
            json!({ "background": "#10141c", "neutral-950": "oklch(0.2 0 0)" })
        );
        let bad_theme = |m: Value| {
            check_manifest(&with(&theme, &m), Some("hello"), &only_manifest)
                .err()
                .unwrap_or_default()
        };
        says(bad_theme(json!({ "api": "1.5" })), "api を 1.6 以上");
        says(bad_theme(json!({ "theme": {} })), "1つ以上");
        says(
            bad_theme(json!({ "theme": { "color-white": "#fff" } })),
            "color-white という名前はありません",
        );
        says(
            bad_theme(json!({ "theme": { "__proto__": "#fff" } })),
            "__proto__ という名前はありません",
        );
        says(
            bad_theme(json!({ "theme": { "background": "red; color: blue" } })),
            "theme.background",
        );
        says(
            bad_theme(json!({ "theme": { "background": "#000 } body { display: none" } })),
            "theme.background",
        );
        says(
            bad_theme(json!({ "theme": { "background": "x".repeat(65) } })),
            "theme.background",
        );
    }
}
