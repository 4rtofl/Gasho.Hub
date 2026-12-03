//! The relay's checks of what browsers and gasho-daemons send (hub.ts of the TypeScript gasho-hub, 4rtofl/Gasho
//! 3cbef57): the commands it relays, and what it keeps of what working servers tell. The words are its own.
use serde_json::{Map, Value, json};

use crate::js::{self, finite, get, has_control, has_space, len, safe_integer, str, truthy};

pub const MAX_PATH: usize = 1024;
const MAX_REPO: usize = 300;
pub const MAX_INPUT: usize = 20_000;
const MAX_NAME: usize = 60;
pub const MAX_SESSION_ID: usize = 100;
const MAX_ENDS: usize = 100;
const MAX_TASK_ID: usize = 100;
const MAX_PUSHED: usize = 100;
pub const MAX_FILE_PATH: usize = 4096;
pub const MAX_WRITE_BYTES: usize = 1024 * 1024;
pub const MAX_FILES: usize = 5;
pub const MAX_FILES_BYTES: usize = 10 * 1024 * 1024;
const MAX_QUESTIONS: usize = 10;
const MAX_OPTIONS: i64 = 20;
const MAX_ANSWER: usize = 4000;

pub const MODELS: [&str; 5] = ["default", "opus", "fable", "sonnet", "haiku"];
pub const EFFORTS: [&str; 5] = ["low", "medium", "high", "xhigh", "max"];
const FEATURES: [&str; 4] = ["model", "effort", "ultracode", "files"];
pub const AGENT_KINDS: [&str; 2] = ["claude", "codex"];
const AGENT_STATUSES: [&str; 3] = ["available", "loginRequired", "unknown"];
const AGENT_OPERATIONS: [&str; 8] = [
    "model",
    "effort",
    "ultracode",
    "files",
    "fork",
    "background",
    "skills",
    "shell",
];

pub fn is_model(v: Option<&Value>) -> bool {
    str(v).is_some_and(|s| MODELS.contains(&s))
}

pub fn is_effort(v: Option<&Value>) -> bool {
    str(v).is_some_and(|s| EFFORTS.contains(&s))
}

/// `^\d{1,9}\.\d{1,9}\.\d{1,9}$`.
pub fn is_version(s: &str) -> bool {
    let parts: Vec<&str> = s.split('.').collect();
    parts.len() == 3
        && parts
            .iter()
            .all(|p| (1..=9).contains(&p.len()) && p.bytes().all(|c| c.is_ascii_digit()))
}

/// An agent's version: x.y.z, with a pre-release after it.
fn is_agent_version(s: &str) -> bool {
    let (core, rest) = match s.find(['-', '+']) {
        Some(i) => (&s[..i], Some(&s[i + 1..])),
        None => (s, None),
    };
    is_version(core)
        && rest.is_none_or(|r| {
            (1..=40).contains(&r.len()) && r.bytes().all(|c| c.is_ascii_alphanumeric() || b".+-".contains(&c))
        })
}

/// `^[a-z][a-z0-9-]{1,31}$`: the plugin a command came from.
fn is_via(s: &str) -> bool {
    crate::catalog::is_id(s)
}

/// Whether a gasho-daemon's version is at least `major.minor`.
pub fn version_at_least(version: Option<&str>, major: i64, minor: i64) -> bool {
    let mut parts = version.unwrap_or("").split('.').map(parse_int);
    let a = parts.next().unwrap_or(0);
    let b = parts.next().unwrap_or(0);
    a > major || (a == major && b >= minor)
}

/// `Number.parseInt(n, 10) || 0`.
fn parse_int(s: &str) -> i64 {
    let s = s.trim_start();
    let (sign, digits) = match s.strip_prefix('-') {
        Some(rest) => (-1, rest),
        None => (1, s.strip_prefix('+').unwrap_or(s)),
    };
    let d: String = digits.chars().take_while(char::is_ascii_digit).collect();
    d.parse::<i64>().map_or(0, |n| sign * n)
}

/// Whether `version` (x.y.z) comes after `than`; an unknown version does not.
fn version_after(version: Option<&str>, than: [i64; 3]) -> bool {
    let Some(v) = version.filter(|v| is_version(v)) else {
        return false;
    };
    let v: Vec<i64> = v.split('.').map(|p| p.parse().unwrap_or(0)).collect();
    for i in 0..3 {
        if v[i] != than[i] {
            return v[i] > than[i];
        }
    }
    false
}

/// What a gasho-daemon that does not list its features (older than 0.6.0) can do with an input.
pub fn legacy_features(daemon_version: Option<&str>) -> Vec<String> {
    if version_at_least(daemon_version, 0, 5) {
        vec!["model".into(), "files".into()]
    } else {
        vec![]
    }
}

/// The agents a gasho-daemon says it found, kept to what is expected.
pub fn agents_of(u: Option<&Value>) -> Option<Value> {
    let u = u.filter(|u| u.is_object() || u.is_array())?;
    let mut agents = Map::new();
    for kind in AGENT_KINDS {
        let Some(a) = get(u, kind).filter(|a| truthy(Some(a))) else {
            continue;
        };
        let status = get(a, "status");
        if !str(status).is_some_and(|s| AGENT_STATUSES.contains(&s)) {
            continue;
        }
        let mut info = Map::new();
        info.insert("status".into(), status.cloned().unwrap_or(Value::Null));
        if let Some(v) = str(get(a, "version")).filter(|v| is_agent_version(v)) {
            info.insert("version".into(), Value::from(v));
        }
        if get(a, "canLaunch") == Some(&Value::Bool(true)) {
            info.insert("canLaunch".into(), Value::Bool(true));
        }
        if let Some(Value::Array(ops)) = get(a, "operations") {
            let mut seen: Vec<Value> = Vec::new();
            for o in ops {
                if str(Some(o)).is_some_and(|s| AGENT_OPERATIONS.contains(&s)) && !seen.contains(o) {
                    seen.push(o.clone());
                }
            }
            info.insert("operations".into(), Value::Array(seen));
        }
        agents.insert(kind.into(), Value::Object(info));
    }
    Some(Value::Object(agents))
}

const UPDATE_STEPS: [&str; 5] = ["install", "check", "wait", "restart", "trial"];
const TRIAL_MAX_MS: f64 = 3_600_000.0;
const DAEMON_INSTALL_COMMAND: &str = "npx @4rtofl/gasho-daemon@latest service install";
pub const UPDATE_TOO_OLD: &str = "この working server の gasho-daemon は古いため、Gasho からは更新できません。working server で npx @4rtofl/gasho-daemon@latest service install を実行してください。";
const LAST_BEFORE_RENAME: [i64; 3] = [0, 21, 1];
const UPDATE_RENAMED: &str = "この working server の gasho-daemon は、パッケージの名前が変わる前の版のため、Gasho からは更新できません。working server の npm の設定に @4rtofl:registry=https://npm.pkg.github.com を足してから、このコマンドを一度実行してください。これからは Gasho から更新できます。";

/// What a gasho-daemon says about updating it, kept to what is expected.
pub fn update_info_of(u: Option<&Value>) -> Option<Value> {
    let x = u.filter(|u| u.is_object() || u.is_array())?;
    let text = |v: Option<&Value>, max: usize| {
        str(v)
            .filter(|s| !s.is_empty())
            .map(|s| Value::from(js::js_slice(s, max)))
    };
    let version = |v: Option<&Value>| str(v).filter(|s| is_version(s)).map(Value::from);
    let at = |v: Option<&Value>| finite(v).and(v.cloned());
    let empty = Value::Object(Map::new());
    let sub = |k: &str| get(x, k).filter(|v| !v.is_null()).unwrap_or(&empty).clone();
    let (p, f, b) = (sub("progress"), sub("failed"), sub("rolledBack"));
    let installed: Vec<Value> = match get(x, "installed") {
        Some(Value::Array(list)) => list
            .iter()
            .filter(|v| version(Some(v)).is_some())
            .take(50)
            .cloned()
            .collect(),
        _ => vec![],
    };
    let step = str(get(&p, "step"))
        .filter(|s| UPDATE_STEPS.contains(s))
        .map(Value::from);
    let progress = match (version(get(&p, "version")), step, at(get(&p, "at"))) {
        (Some(v), Some(s), Some(a)) => Some(json!({ "version": v, "step": s, "at": a })),
        _ => None,
    };
    let failed = match (
        version(get(&f, "version")),
        text(get(&f, "error"), 2000),
        at(get(&f, "at")),
    ) {
        (Some(v), Some(e), Some(a)) => Some(json!({ "version": v, "error": e, "at": a })),
        _ => None,
    };
    let rolled_back = match (version(get(&b, "from")), version(get(&b, "to")), at(get(&b, "at"))) {
        (Some(from), Some(to), Some(a)) => Some(js::object([
            ("from", Some(from)),
            ("to", Some(to)),
            ("error", text(get(&b, "error"), 2000)),
            ("at", Some(a)),
        ])),
        _ => None,
    };
    let trial = get(x, "trialMs")
        .filter(|v| v.as_f64().is_some_and(|t| t > 0.0 && t <= TRIAL_MAX_MS))
        .cloned();
    Some(js::object([
        (
            "canUpdate",
            Some(Value::Bool(get(x, "canUpdate") == Some(&Value::Bool(true)))),
        ),
        ("reason", text(get(x, "reason"), 500)),
        ("command", text(get(x, "command"), 300)),
        ("installed", (!installed.is_empty()).then_some(Value::Array(installed))),
        ("previous", version(get(x, "previous"))),
        ("progress", progress),
        ("failed", failed),
        ("rolledBack", rolled_back),
        ("trialMs", trial),
    ]))
}

/// What a gasho-daemon of `daemon_version` says about updating it; one from before the package was renamed is told to
/// be moved by hand.
pub fn update_info_for(daemon_version: Option<&str>, u: Option<&Value>) -> Option<Value> {
    let mut info = update_info_of(u)?;
    if version_after(daemon_version, LAST_BEFORE_RENAME) {
        return Some(info);
    }
    let m = info.as_object_mut()?;
    m.insert("canUpdate".into(), Value::Bool(false));
    m.insert("reason".into(), Value::from(UPDATE_RENAMED));
    m.insert("command".into(), Value::from(DAEMON_INSTALL_COMMAND));
    m.remove("installed");
    m.remove("previous");
    Some(info)
}

/// A path inside a session's folder: an error message, or `None`.
pub fn file_path_error(p: Option<&Value>, file: bool) -> Option<String> {
    let Some(p) = str(p).filter(|p| len(p) <= MAX_FILE_PATH && !p.contains('\0')) else {
        return Some("パスの指定が正しくありません。".into());
    };
    if p.is_empty() {
        return file.then(|| "ファイルを指定してください。".into());
    }
    if p.starts_with('/') || p.split('/').any(|s| s.is_empty() || s == "." || s == "..") {
        return Some("セッションのフォルダーの中のパスを指定してください。".into());
    }
    None
}

/// A session's name: an error message, or `None` when it is fine (or left out where not required).
fn name_error(name: Option<&Value>, required: bool) -> Option<String> {
    if name.is_none() && !required {
        return None;
    }
    let Some(n) = str(name).filter(|n| !js::js_trim(n).is_empty()) else {
        return Some("名前を入れてください。".into());
    };
    if len(js::js_trim(n)) > MAX_NAME {
        return Some(format!("名前は{MAX_NAME}文字までです。"));
    }
    if has_control(n) {
        return Some("名前に改行や制御文字は使えません。".into());
    }
    None
}

/// The name given to a worktree: `Ok(None)` to take it away, or an error message.
pub fn worktree_name_of(name: Option<&Value>) -> Result<Option<String>, String> {
    let Some(name) = name else { return Ok(None) };
    let Some(name) = name.as_str() else {
        return Err("名前が正しくありません。".into());
    };
    let trimmed = js::js_trim(name);
    if len(trimmed) > MAX_NAME {
        return Err(format!("名前は{MAX_NAME}文字までです。"));
    }
    if has_control(trimmed) {
        return Err("名前に改行や制御文字は使えません。".into());
    }
    Ok((!trimmed.is_empty()).then(|| trimmed.to_owned()))
}

/// An absolute path on a working server: an error message, or `None`.
pub fn folder_error(dir: Option<&Value>) -> Option<String> {
    match str(dir) {
        Some(d) if d.starts_with('/') && len(d) <= MAX_PATH && !has_control(d) => None,
        _ => Some("フォルダーを絶対パスで指定してください。".into()),
    }
}

fn folder_name_error(name: Option<&Value>) -> Option<String> {
    let Some(name) = str(name).filter(|n| !n.is_empty()) else {
        return Some("フォルダーの名前を入れてください。".into());
    };
    if name != js::js_trim(name) {
        return Some("フォルダーの名前の前後に空白は使えません。".into());
    }
    if name == "." || name == ".." || name.contains('/') || name.starts_with('-') || has_control(name) {
        return Some("このフォルダーの名前は使えません。".into());
    }
    if name.len() > 255 {
        return Some("フォルダーの名前が長すぎます。".into());
    }
    None
}

fn answers_error(answers: Option<&Value>) -> Option<String> {
    let wrong = || Some("質問への答えが正しくありません。".to_owned());
    let Some(Value::Array(list)) = answers else {
        return wrong();
    };
    if list.is_empty() || list.len() > MAX_QUESTIONS {
        return wrong();
    }
    for a in list {
        let picked = get(a, "picked");
        let text = get(a, "text");
        let Some(Value::Array(picked)) = picked else {
            return wrong();
        };
        if picked.len() > MAX_OPTIONS as usize {
            return wrong();
        }
        if !picked
            .iter()
            .all(|k| safe_integer(Some(k)).is_some_and(|k| (0..MAX_OPTIONS).contains(&k)))
        {
            return wrong();
        }
        if text.is_some() && !text.is_some_and(Value::is_string) {
            return wrong();
        }
        if str(text).is_some_and(|t| len(t) > MAX_ANSWER) {
            return Some(format!("答えは{MAX_ANSWER}文字までです。"));
        }
    }
    None
}

/// How an answer to a permission request is recorded (`r`: the request, when it is known).
pub fn answer_summary(cmd: &Value, r: Option<&Value>) -> String {
    let decision = str(get(cmd, "decision")).unwrap_or_default();
    let message = str(get(cmd, "message")).map(js::js_trim).filter(|m| !m.is_empty());
    let answers = get(cmd, "answers").filter(|a| !a.is_null());
    if decision != "deny"
        && let (Some(Value::Array(questions)), Some(answers)) = (r.and_then(|r| get(r, "questions")), answers)
    {
        let parts: Vec<String> = questions
            .iter()
            .enumerate()
            .map(|(i, q)| {
                let a = answers.get(i);
                let mut chosen: Vec<String> = a
                    .and_then(|a| get(a, "picked"))
                    .and_then(Value::as_array)
                    .map(|p| {
                        p.iter()
                            .map(|k| {
                                safe_integer(Some(k))
                                    .and_then(|k| usize::try_from(k).ok())
                                    .and_then(|k| get(q, "options").and_then(|o| o.get(k)))
                                    .and_then(|o| str(get(o, "label")))
                                    .unwrap_or("?")
                                    .to_owned()
                            })
                            .collect()
                    })
                    .unwrap_or_default();
                if let Some(t) = a
                    .and_then(|a| str(get(a, "text")))
                    .map(js::js_trim)
                    .filter(|t| !t.is_empty())
                {
                    chosen.push(t.to_owned());
                }
                let header = get(q, "header")
                    .filter(|h| !h.is_null())
                    .or_else(|| get(q, "question"))
                    .map(js::string)
                    .unwrap_or_else(|| "undefined".into());
                format!("{header} → {}", chosen.join(", "))
            })
            .collect();
        return js::js_slice(&format!("[answer] {}", parts.join(" / ")), 300);
    }
    if let Some(r) = r.filter(|r| get(r, "plan").is_some()) {
        let summary = str(get(r, "summary")).unwrap_or_default();
        if decision != "deny" {
            return js::js_slice(js::js_trim(&format!("[approve] {summary}")), 300);
        }
        if let Some(m) = message {
            return js::js_slice(&format!("[revise] {m}"), 300);
        }
    }
    let what = r.map_or(String::new(), |r| {
        let tool = get(r, "toolName").map(js::string).unwrap_or_else(|| "undefined".into());
        let summary = get(r, "summary")
            .filter(|s| !s.is_null())
            .map(js::string)
            .unwrap_or_default();
        js::js_trim(&format!("{tool} {summary}")).to_owned()
    });
    let message = message.map_or(String::new(), |m| format!(" — {m}"));
    js::js_slice(js::js_trim(&format!("[{decision}] {what}{message}")), 300)
}

const BASE64_ALPHABET: &str = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789+/";

/// `^[A-Za-z0-9+/]*={0,2}$`.
pub fn is_base64(s: &str) -> bool {
    let body = s.trim_end_matches('=');
    s.len() - body.len() <= 2 && body.chars().all(|c| BASE64_ALPHABET.contains(c))
}

/// Size of the data a base64 string holds.
pub fn base64_bytes(data: &str) -> usize {
    let n = data.len() * 3 / 4;
    n - if data.ends_with("==") {
        2
    } else {
        usize::from(data.ends_with('='))
    }
}

/// The days a working server told, without what cannot be one: at most the last 400.
pub fn token_days_of(v: Option<&Value>) -> Vec<(String, i64)> {
    let Some(Value::Array(list)) = v else { return vec![] };
    let days: Vec<(String, i64)> = list
        .iter()
        .filter_map(|d| {
            let d = d.as_array()?;
            let day = d.first()?.as_str()?;
            let ok = day.len() == 10
                && day.bytes().enumerate().all(|(i, c)| {
                    if i == 4 || i == 7 {
                        c == b'-'
                    } else {
                        c.is_ascii_digit()
                    }
                });
            let tokens = safe_integer(d.get(1)).filter(|t| *t >= 0)?;
            ok.then(|| (day.to_owned(), tokens))
        })
        .collect();
    let skip = days.len().saturating_sub(400);
    days.into_iter().skip(skip).collect()
}

fn is_window(w: Option<&Value>) -> bool {
    let Some(w) = w else { return false };
    finite(get(w, "percent")).is_some() && get(w, "resetsAt").is_none_or(|r| finite(Some(r)).is_some())
}

/// Whether a working server's plan usage has what the browsers read of it.
pub fn is_plan_usage(u: Option<&Value>) -> bool {
    let Some(u) = u else { return false };
    get(u, "at").is_some_and(Value::is_number)
        && get(u, "available").is_some_and(Value::is_boolean)
        && ["fiveHour", "sevenDay", "sevenDaySonnet"]
            .iter()
            .all(|k| get(u, k).is_none() || is_window(get(u, k)))
        && get(u, "models").and_then(Value::as_array).is_some_and(|models| {
            models.len() <= 20
                && models
                    .iter()
                    .all(|m| is_window(Some(m)) && str(get(m, "name")).is_some_and(|n| (1..=40).contains(&len(n))))
        })
}

pub fn is_memory(m: Option<&Value>) -> bool {
    let Some(m) = m else { return false };
    match (finite(get(m, "total")), finite(get(m, "used"))) {
        (Some(total), Some(used)) => total > 0.0 && used >= 0.0 && used <= total,
        _ => false,
    }
}

pub fn is_session_list(v: Option<&Value>) -> bool {
    v.and_then(Value::as_array).is_some_and(|list| {
        list.iter()
            .all(|s| s.is_object() && str(get(s, "sessionId")).is_some() && str(get(s, "cwd")).is_some())
    })
}

pub fn is_hook_event(e: Option<&Value>) -> bool {
    e.is_some_and(|e| {
        e.is_object()
            && str(get(e, "sessionId")).is_some()
            && str(get(e, "event")).is_some()
            && finite(get(e, "at")).is_some()
    })
}

/// The features of an input a working server's gasho-daemon handles.
pub fn features_of(v: Option<&Value>) -> Option<Value> {
    let Some(Value::Array(list)) = v else { return None };
    let mut seen: Vec<Value> = Vec::new();
    for f in list {
        if str(Some(f)).is_some_and(|s| FEATURES.contains(&s)) && !seen.contains(f) {
            seen.push(f.clone());
        }
    }
    Some(Value::Array(seen))
}

fn via_error(cmd: &Value) -> Option<String> {
    let via = get(cmd, "via")?;
    if str(Some(via)).is_some_and(is_via) {
        None
    } else {
        Some("送ったプラグインの指定が正しくありません。".into())
    }
}

fn is_sha(s: &str) -> bool {
    (7..=40).contains(&s.len()) && s.bytes().all(|c| c.is_ascii_hexdigit())
}

/// `/^\s*\/<word>(?=\s|$)/i`.
fn starts_with_command(text: &str, word: &str) -> bool {
    let t = text.trim_start_matches(|c: char| c.is_whitespace() || c == '\u{feff}');
    let Some(rest) = t.strip_prefix('/') else { return false };
    if rest.len() < word.len() || !rest[..word.len()].eq_ignore_ascii_case(word) {
        return false;
    }
    rest[word.len()..]
        .chars()
        .next()
        .is_none_or(|c| c.is_whitespace() || c == '\u{feff}')
}

/// `/^\s*\/effort\s+ultracode\s+(on|off)\s*$/i`.
fn is_effort_ultracode(text: &str) -> bool {
    let words: Vec<String> = text.split_whitespace().map(str::to_lowercase).collect();
    let starts = text.trim_start().starts_with('/');
    starts
        && words.len() == 3
        && words[0] == "/effort"
        && words[1] == "ultracode"
        && (words[2] == "on" || words[2] == "off")
}

/// Checks a command from a browser; an error message or `None`.
pub fn validate_command(cmd: &Value) -> Option<String> {
    // `"sessionId" in cmd`: any command that names a session names it rightly.
    if let Some(sid) = get(cmd, "sessionId")
        && !str(Some(sid)).is_some_and(|s| !s.is_empty() && len(s) <= MAX_SESSION_ID)
    {
        return Some("セッションの指定が正しくありません。".into());
    }
    let t = str(get(cmd, "type")).unwrap_or_default();
    let v = |k: &str| get(cmd, k);
    match t {
        "session.launch" => {
            if !str(v("cwd")).is_some_and(|c| c.starts_with('/') && len(c) <= 1024) {
                return Some("フォルダーを絶対パスで指定してください。".into());
            }
            if v("name").is_some() && !str(v("name")).is_some_and(|n| len(n) <= 60) {
                return Some("名前は60文字までです。".into());
            }
            if v("trust").is_some() && !v("trust").is_some_and(Value::is_boolean) {
                return Some("信頼の指定が正しくありません。".into());
            }
            if v("agent").is_some() && !str(v("agent")).is_some_and(|a| AGENT_KINDS.contains(&a)) {
                return Some("エージェントの指定が正しくありません。".into());
            }
            if v("effort").is_some() && !is_effort(v("effort")) {
                return Some("Effort の指定が正しくありません。".into());
            }
            if v("model").is_some() && !is_model(v("model")) {
                return Some("モデルの指定が正しくありません。".into());
            }
            None
        }
        "folder.create" => folder_error(v("parent")).or_else(|| folder_name_error(v("name"))),
        "repo.clone" => {
            let Some(repo) = str(v("repo")).filter(|r| !js::js_trim(r).is_empty()) else {
                return Some("clone するリポジトリを入れてください。".into());
            };
            if len(repo) > MAX_REPO || has_space(repo) || has_control(repo) || repo.starts_with('-') {
                return Some("リポジトリの指定が正しくありません。".into());
            }
            folder_error(v("parent")).or_else(|| {
                if v("name").is_none() {
                    None
                } else {
                    folder_name_error(v("name"))
                }
            })
        }
        "session.input" => validate_input(cmd),
        "session.remove" => via_error(cmd),
        "session.interrupt" | "session.resume" | "session.wake" | "session.skills" => None,
        "session.end" => {
            let ok = v("sessionIds").and_then(Value::as_array).is_some_and(|ids| {
                !ids.is_empty()
                    && ids.len() <= MAX_ENDS
                    && ids
                        .iter()
                        .all(|id| str(Some(id)).is_some_and(|s| !s.is_empty() && len(s) <= MAX_SESSION_ID))
            });
            if ok {
                None
            } else {
                Some("会話の指定が正しくありません。".into())
            }
        }
        "session.stopTask" => {
            if v("taskId").is_some() && !str(v("taskId")).is_some_and(|s| !s.is_empty() && len(s) <= MAX_TASK_ID) {
                return Some("タスクの指定が正しくありません。".into());
            }
            None
        }
        "session.history" => {
            if !str(v("cwd")).is_some_and(|c| c.starts_with('/') && len(c) <= 1024) {
                return Some("フォルダーを絶対パスで指定してください。".into());
            }
            if v("subfolders").is_some() && !v("subfolders").is_some_and(Value::is_boolean) {
                return Some("中のフォルダーの指定が正しくありません。".into());
            }
            None
        }
        "repo.register" | "repo.unregister" => {
            if str(v("path")).is_some_and(|p| p.starts_with('/') && len(p) <= 1024) {
                None
            } else {
                Some("フォルダーを絶対パスで指定してください。".into())
            }
        }
        "session.rename" => name_error(v("name"), true),
        "session.fork" => name_error(v("name"), false),
        "permission.answer" => {
            if !str(v("permissionId")).is_some_and(|p| !p.is_empty() && len(p) <= 100) {
                return Some("確認の指定が正しくありません。".into());
            }
            if !str(v("decision")).is_some_and(|d| ["allow", "always", "deny"].contains(&d)) {
                return Some("答えの指定が正しくありません。".into());
            }
            if v("answers").is_some()
                && let Some(wrong) = answers_error(v("answers"))
            {
                return Some(wrong);
            }
            if v("mode").is_some() && !str(v("mode")).is_some_and(|m| m == "auto" || m == "default") {
                return Some("計画を承認したあとの進め方の指定が正しくありません。".into());
            }
            if v("message").is_some() && !str(v("message")).is_some_and(|m| len(m) <= MAX_INPUT) {
                return Some(format!("伝えることは{MAX_INPUT}文字までです。"));
            }
            None
        }
        "daemon.update" => {
            if str(v("version")).is_some_and(is_version) {
                None
            } else {
                Some("版の指定が正しくありません。".into())
            }
        }
        "worktree.remove" => {
            if !str(v("path")).is_some_and(|p| p.starts_with('/') && len(p) <= MAX_PATH) {
                return Some("worktree のフォルダーを絶対パスで指定してください。".into());
            }
            if v("branch").is_some()
                && !str(v("branch")).is_some_and(|b| {
                    !b.is_empty() && len(b) <= 250 && !b.starts_with('-') && !has_space(b) && !has_control(b)
                })
            {
                return Some("ブランチの指定が正しくありません。".into());
            }
            if v("force").is_some() && !v("force").is_some_and(Value::is_boolean) {
                return Some("force の指定が正しくありません。".into());
            }
            if v("pushed").is_some()
                && !v("pushed")
                    .and_then(Value::as_array)
                    .is_some_and(|p| p.len() <= MAX_PUSHED && p.iter().all(|c| str(Some(c)).is_some_and(is_sha)))
            {
                return Some("push 済みとして数える commit の指定が正しくありません。".into());
            }
            via_error(cmd)
        }
        "file.write" => {
            if let Some(wrong) = file_path_error(v("path"), true) {
                return Some(wrong);
            }
            let Some(content) = str(v("content")) else {
                return Some("ファイルの中身が正しくありません。".into());
            };
            if content.len() > MAX_WRITE_BYTES {
                return Some(format!("保存できるのは {}MB までです。", MAX_WRITE_BYTES / 1024 / 1024));
            }
            if v("baseHash").is_some()
                && !str(v("baseHash")).is_some_and(|h| {
                    h.len() == 64 && h.bytes().all(|c| c.is_ascii_digit() || (b'a'..=b'f').contains(&c))
                })
            {
                return Some("ファイルの版の指定が正しくありません。".into());
            }
            if v("create").is_some() && !v("create").is_some_and(Value::is_boolean) {
                return Some("作成の指定が正しくありません。".into());
            }
            None
        }
        _ => Some("不明な命令です。".into()),
    }
}

fn validate_input(cmd: &Value) -> Option<String> {
    let v = |k: &str| get(cmd, k);
    let empty = Value::Array(vec![]);
    let files = v("files").filter(|f| !f.is_null()).unwrap_or(&empty);
    let (Some(text), Some(files)) = (str(v("text")), files.as_array()) else {
        return Some("入力が正しくありません。".into());
    };
    if js::js_trim(text).is_empty() && files.is_empty() {
        return Some("入力が空です。".into());
    }
    if len(text) > MAX_INPUT {
        return Some(format!("入力が長すぎます（{MAX_INPUT} 文字まで）。"));
    }
    if v("model").is_some() && !is_model(v("model")) {
        return Some("モデルの指定が正しくありません。".into());
    }
    if v("effort").is_some() && !is_effort(v("effort")) {
        return Some("Effort の指定が正しくありません。".into());
    }
    if v("ultracode").is_some() && !v("ultracode").is_some_and(Value::is_boolean) {
        return Some("Ultracode の指定が正しくありません。".into());
    }
    if v("via").is_some() && !str(v("via")).is_some_and(is_via) {
        return Some("送ったプラグインの指定が正しくありません。".into());
    }
    if starts_with_command(text, "model") {
        return Some("モデルは、入力欄のモデルの選択で切り替えてください。/model で切り替えると、これから始めるすべてのセッションの既定のモデルも変わります。".into());
    }
    if starts_with_command(text, "effort") && !is_effort_ultracode(text) {
        return Some("Effort は、入力欄の Effort のボタンで切り替えてください。/effort で切り替えると、これから始めるすべてのセッションの既定の Effort も変わります（/effort ultracode on と off は、このセッションだけなので送れます）。".into());
    }
    let start = text.trim_start_matches(|c: char| c.is_whitespace() || c == '\u{feff}');
    if let Some(rest) = start.strip_prefix('!') {
        if js::js_trim(rest).is_empty() {
            return Some("「!」のあとに、実行するコマンドを入れてください。".into());
        }
        if !files.is_empty() {
            return Some("シェルのコマンド（「!」で始まる入力）には、ファイルを添付できません。".into());
        }
    }
    if files.len() > MAX_FILES {
        return Some(format!("添付できるファイルは {MAX_FILES} 個までです。"));
    }
    let mut total = 0;
    for f in files {
        if !str(get(f, "name")).is_some_and(|n| !n.is_empty() && len(n) <= 255) {
            return Some("ファイル名が正しくありません。".into());
        }
        let Some(data) = str(get(f, "data")).filter(|d| len(d).is_multiple_of(4) && is_base64(d)) else {
            return Some("ファイルの中身が正しくありません。".into());
        };
        total += base64_bytes(data);
    }
    if total > MAX_FILES_BYTES {
        return Some(format!(
            "添付できるのは、合わせて {}MB までです。",
            MAX_FILES_BYTES / 1024 / 1024
        ));
    }
    None
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn versions() {
        assert!(version_at_least(Some("0.11.2"), 0, 11));
        assert!(!version_at_least(Some("0.9.9"), 0, 10));
        assert!(!version_at_least(None, 0, 1));
        assert!(version_at_least(Some("1"), 0, 99));
        assert!(version_after(Some("0.21.2"), [0, 21, 1]));
        assert!(!version_after(Some("0.21.1"), [0, 21, 1]));
    }

    #[test]
    fn commands() {
        assert_eq!(
            validate_command(&json!({ "type": "nope" })).as_deref(),
            Some("不明な命令です。")
        );
        assert_eq!(
            validate_command(&json!({ "type": "session.input", "sessionId": "", "text": "x" })).as_deref(),
            Some("セッションの指定が正しくありません。")
        );
        assert_eq!(
            validate_command(&json!({ "type": "session.input", "sessionId": "s", "text": " /model opus" }))
                .map(|s| s.starts_with("モデルは")),
            Some(true)
        );
        assert_eq!(
            validate_command(&json!({ "type": "session.input", "sessionId": "s", "text": "/effort ultracode on" })),
            None
        );
        assert_eq!(
            validate_command(&json!({ "type": "session.input", "sessionId": "s", "text": " ! " })).as_deref(),
            Some("「!」のあとに、実行するコマンドを入れてください。")
        );
        assert_eq!(
            validate_command(&json!({ "type": "session.interrupt", "sessionId": "s" })),
            None
        );
    }

    #[test]
    fn base64() {
        assert!(is_base64("aGk="));
        assert!(!is_base64("a=b="));
        assert_eq!(base64_bytes("aGk="), 2);
    }

    /// apps/hub/test/hub.test.ts:1204 (4rtofl/Gasho 3cbef57).
    #[test]
    fn validate_command_checks_an_answer_to_a_permission_request() {
        let ok = json!({ "type": "permission.answer", "sessionId": "s1", "permissionId": "p1", "decision": "allow" });
        let with = |extra: Value| {
            let mut c = ok.clone();
            for (k, v) in extra.as_object().unwrap() {
                c[k] = v.clone();
            }
            validate_command(&c)
        };
        assert_eq!(validate_command(&ok), None);
        assert_eq!(with(json!({ "decision": "always" })), None);
        assert!(with(json!({ "permissionId": "" })).is_some());
        assert!(with(json!({ "decision": "maybe" })).is_some());
        // Answers to Claude's questions, the mode an approved plan goes on in, and what to tell Claude on a denial.
        assert_eq!(
            with(json!({ "answers": [{ "picked": [1] }, { "picked": [0, 2], "text": "ほかにも" }] })),
            None
        );
        assert_eq!(
            with(json!({ "answers": [{ "picked": [], "text": "どちらでもない" }] })),
            None
        );
        assert!(with(json!({ "answers": [] })).is_some());
        assert!(with(json!({ "answers": [{ "picked": [-1] }] })).is_some());
        assert!(with(json!({ "answers": [{ "picked": [1.5] }] })).is_some());
        assert!(with(json!({ "answers": [{ "picked": "1" }] })).is_some());
        assert!(with(json!({ "answers": [{ "picked": [], "text": 3 }] })).is_some());
        assert!(
            with(json!({ "answers": [{ "picked": [], "text": "あ".repeat(4001) }] }))
                .unwrap_or_default()
                .contains("4000文字まで")
        );
        assert_eq!(with(json!({ "mode": "auto" })), None);
        assert_eq!(with(json!({ "mode": "default" })), None);
        assert!(with(json!({ "mode": "bypassPermissions" })).is_some());
        assert_eq!(
            with(json!({ "decision": "deny", "message": "ファイル名を変えて" })),
            None
        );
        assert!(with(json!({ "decision": "deny", "message": "x".repeat(20_001) })).is_some());
    }
}
