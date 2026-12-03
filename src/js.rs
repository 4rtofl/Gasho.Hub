//! What the TypeScript gasho-hub's checks mean, for JSON values: JavaScript's typeof, truthiness, Number.isSafeInteger,
//! string lengths in UTF-16 units, \p{Cc}. The relay keeps to them so that it takes and refuses what it took and refused.
use serde_json::{Map, Value};

pub use crate::notify::{js_slice, js_trim};

/// `typeof v === "string"`.
pub fn str(v: Option<&Value>) -> Option<&str> {
    v.and_then(Value::as_str)
}

/// A property of a message as JavaScript reads it: none for what is not an object.
pub fn get<'a>(v: &'a Value, key: &str) -> Option<&'a Value> {
    v.as_object().and_then(|m| m.get(key))
}

/// JavaScript's truthiness.
pub fn truthy(v: Option<&Value>) -> bool {
    match v {
        None | Some(Value::Null) => false,
        Some(Value::Bool(b)) => *b,
        Some(Value::Number(n)) => n.as_f64().is_some_and(|f| f != 0.0 && !f.is_nan()),
        Some(Value::String(s)) => !s.is_empty(),
        Some(_) => true,
    }
}

/// `Number.isSafeInteger(v)`.
pub fn safe_integer(v: Option<&Value>) -> Option<i64> {
    let n = v?.as_number()?;
    if let Some(i) = n.as_i64() {
        return (i.unsigned_abs() <= 9_007_199_254_740_991).then_some(i);
    }
    let f = n.as_f64()?;
    (f.fract() == 0.0 && f.abs() <= 9_007_199_254_740_991.0).then_some(f as i64)
}

/// `typeof v === "number" && Number.isFinite(v)`.
pub fn finite(v: Option<&Value>) -> Option<f64> {
    v?.as_f64().filter(|f| f.is_finite())
}

/// A string's length as JavaScript counts it.
pub fn len(s: &str) -> usize {
    s.encode_utf16().count()
}

/// `/\p{Cc}/u.test(s)`: a control character.
pub fn has_control(s: &str) -> bool {
    s.chars().any(char::is_control)
}

/// `/\s/.test(s)` as JavaScript reads white space.
pub fn has_space(s: &str) -> bool {
    s.chars().any(|c| c.is_whitespace() || c == '\u{feff}')
}

/// A JSON object from pairs, leaving out the values that are `None` (JavaScript's undefined).
pub fn object<const N: usize>(pairs: [(&str, Option<Value>); N]) -> Value {
    let mut m = Map::new();
    for (k, v) in pairs {
        if let Some(v) = v {
            m.insert(k.to_owned(), v);
        }
    }
    Value::Object(m)
}

/// Sets a key, or takes it away for `None` (assigning undefined).
pub fn set(m: &mut Map<String, Value>, key: &str, v: Option<Value>) {
    match v {
        Some(v) => {
            m.insert(key.to_owned(), v);
        }
        None => {
            m.remove(key);
        }
    }
}

/// `String(v)` for what can be shown in a message.
pub fn string(v: &Value) -> String {
    match v {
        Value::String(s) => s.clone(),
        Value::Null => "null".into(),
        Value::Object(_) => "[object Object]".into(),
        Value::Array(a) => a
            .iter()
            .map(|x| if x.is_null() { String::new() } else { string(x) })
            .collect::<Vec<_>>()
            .join(","),
        Value::Number(n) if !n.is_i64() && !n.is_u64() => number(n.as_f64().unwrap_or(f64::NAN)),
        other => other.to_string(),
    }
}

/// A number as JavaScript writes it (`String(n)`): no ".0" for a whole number.
pub fn number(n: f64) -> String {
    if n.is_nan() {
        return "NaN".into();
    }
    if n.is_infinite() {
        return if n > 0.0 { "Infinity".into() } else { "-Infinity".into() };
    }
    if n.fract() == 0.0 && n.abs() < 1e21 {
        return format!("{n:.0}");
    }
    n.to_string()
}

/// What JavaScript's encodeURIComponent leaves as it is.
const COMPONENT: &percent_encoding::AsciiSet = &percent_encoding::NON_ALPHANUMERIC
    .remove(b'-')
    .remove(b'_')
    .remove(b'.')
    .remove(b'!')
    .remove(b'~')
    .remove(b'*')
    .remove(b'\'')
    .remove(b'(')
    .remove(b')');

/// JavaScript's encodeURIComponent.
pub fn encode_uri_component(s: &str) -> String {
    percent_encoding::utf8_percent_encode(s, COMPONENT).to_string()
}

/// Bytes of a string as UTF-8 (Buffer.byteLength).
pub fn byte_len(s: &str) -> usize {
    s.len()
}

/// An error of the file system as Node.js words it ("EACCES: permission denied, open '<path>'"), which is what the
/// TypeScript gasho-hub shows for a folder it cannot read.
pub fn node_error(e: &std::io::Error, syscall: &str, path: &std::path::Path) -> String {
    let (code, text) = match e.raw_os_error() {
        Some(1) => ("EPERM", "operation not permitted"),
        Some(2) => ("ENOENT", "no such file or directory"),
        Some(5) => ("EIO", "i/o error"),
        Some(13) => ("EACCES", "permission denied"),
        Some(20) => ("ENOTDIR", "not a directory"),
        Some(21) => ("EISDIR", "illegal operation on a directory"),
        Some(24) => ("EMFILE", "too many open files"),
        Some(40) => ("ELOOP", "too many symbolic links encountered"),
        _ => return e.to_string(),
    };
    format!("{code}: {text}, {syscall} '{}'", path.display())
}

#[cfg(test)]
mod tests {
    use super::*;
    use serde_json::json;

    #[test]
    fn javascript_checks() {
        assert_eq!(safe_integer(Some(&json!(3))), Some(3));
        assert_eq!(safe_integer(Some(&json!(3.0))), Some(3));
        assert_eq!(safe_integer(Some(&json!(3.5))), None);
        assert_eq!(safe_integer(Some(&json!("3"))), None);
        assert!(truthy(Some(&json!("x"))));
        assert!(!truthy(Some(&json!(0))));
        assert!(truthy(Some(&json!({}))));
        assert_eq!(len("😀"), 2);
        assert!(has_control("a\nb"));
        assert!(!has_control("a b"));
    }
}
