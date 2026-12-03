//! The images and videos Claude sends to the person in a session (Claude Code's SendUserFile), served to browsers over
//! HTTP (media.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57): GET /media/<machine>/<session>?path=<the file's
//! path on the working server>. The Gasho server asks the working server for the file part by part, as the browser
//! reads it, and answers Range requests: a video then starts to play at once and can be sought, and Safari plays a
//! video only from a server that answers them.
use axum::body::Body;
use axum::extract::Request;
use axum::http::{HeaderMap, Method, Response, StatusCode, header};

use crate::relay::hub::MAX_MEDIA_PART;
use crate::relay::{self, MediaAnswer};

/// The bytes a Range header asks for, of a file of `size` bytes (`[start, end]`, end included).
#[derive(Debug, PartialEq, Eq)]
pub enum ByteRange {
    Part(i64, i64),
    Unsatisfiable,
}

/// `Number.MAX_SAFE_INTEGER`.
const MAX_SAFE: i64 = 9_007_199_254_740_991;

/// The bytes a Range header asks for: `Unsatisfiable` when the file has none of them, `None` when the whole file is to
/// be sent (no Range, one that is not understood, or several ranges, which a server may answer with the whole file).
pub fn byte_range(header: Option<&str>, size: i64) -> Option<ByteRange> {
    // /^\s*bytes\s*=\s*(\d*)\s*-\s*(\d*)\s*$/i
    let h = header?.trim();
    if h.len() < 5 || !h[..5].eq_ignore_ascii_case("bytes") {
        return None;
    }
    let rest = h[5..].trim_start().strip_prefix('=')?;
    let (from, to) = rest.split_once('-')?;
    let (from, to) = (from.trim(), to.trim());
    if !from.bytes().all(|c| c.is_ascii_digit()) || !to.bytes().all(|c| c.is_ascii_digit()) {
        return None;
    }
    // JavaScript's Number() of a long string of digits: past what an i64 holds is past the safe integers too.
    let number = |s: &str| s.parse::<i64>().unwrap_or(i64::MAX);
    match (from.is_empty(), to.is_empty()) {
        (true, true) => None,
        (true, false) => {
            // The last `to` bytes.
            let n = number(to);
            if n == 0 || size == 0 {
                return Some(ByteRange::Unsatisfiable);
            }
            Some(ByteRange::Part((size - n.min(size)).max(0), size - 1))
        }
        _ => {
            let start = number(from);
            let last = if to.is_empty() { MAX_SAFE } else { number(to) };
            if start > MAX_SAFE || last > MAX_SAFE || last < start {
                return None;
            }
            if start >= size {
                return Some(ByteRange::Unsatisfiable);
            }
            Some(ByteRange::Part(start, last.min(size - 1)))
        }
    }
}

/// Whether an If-None-Match header names `etag` (or any).
fn matches(header: Option<&str>, etag: &str) -> bool {
    header.is_some_and(|h| {
        h.split(',').any(|t| {
            let tag = t.trim();
            tag == "*" || tag == etag || tag.strip_prefix("W/") == Some(etag)
        })
    })
}

fn fail(status: u16, error: &str) -> Response<Body> {
    Response::builder()
        .status(status)
        .header(header::CONTENT_TYPE, "text/plain; charset=utf-8")
        .header(header::CACHE_CONTROL, "no-store")
        .body(Body::from(error.to_owned()))
        .expect("a response")
}

/// A number in base 36, as JavaScript's toString(36).
fn base36(mut n: i64) -> String {
    if n == 0 {
        return "0".into();
    }
    let negative = n < 0;
    let mut digits = Vec::new();
    while n != 0 {
        let d = (n % 36).unsigned_abs() as u8;
        digits.push(if d < 10 { b'0' + d } else { b'a' + d - 10 });
        n /= 36;
    }
    if negative {
        digits.push(b'-');
    }
    digits.reverse();
    String::from_utf8(digits).expect("ASCII")
}

/// JavaScript's toUTCString of a time in milliseconds.
fn utc_string(ms: i64) -> String {
    chrono::DateTime::from_timestamp_millis(ms).map_or_else(
        || "Invalid Date".to_owned(),
        |t| t.format("%a, %d %b %Y %H:%M:%S GMT").to_string(),
    )
}

fn header_str(headers: &HeaderMap, name: header::HeaderName) -> Option<&str> {
    headers.get(name).and_then(|v| v.to_str().ok())
}

/// The `path` of the query, as URLSearchParams reads it.
fn query_path(query: Option<&str>) -> String {
    let Some(q) = query else { return String::new() };
    for pair in q.split('&') {
        let (k, v) = pair.split_once('=').unwrap_or((pair, ""));
        let decode = |s: &str| {
            percent_encoding::percent_decode_str(&s.replace('+', " "))
                .decode_utf8_lossy()
                .into_owned()
        };
        if decode(k) == "path" {
            return decode(v);
        }
    }
    String::new()
}

/// Answers GET (and HEAD) /media/<machine>/<session>?path=… for a registered browser: the image or video, whole or the
/// range asked for, read from the working server part by part. The working server reads only images and videos that
/// the session's conversation sent; the type it gives is the only one answered with.
pub async fn serve(request: Request) -> Response<Body> {
    let method = request.method().clone();
    if method != Method::GET && method != Method::HEAD {
        return Response::builder()
            .status(405)
            .header(header::ALLOW, "GET, HEAD")
            .header(header::CONTENT_TYPE, "text/plain; charset=utf-8")
            .body(Body::from("method not allowed"))
            .expect("a response");
    }
    let segments: Vec<&str> = request.uri().path()["/media/".len()..].split('/').collect();
    let decoded: Option<Vec<String>> = (segments.len() == 2)
        .then(|| segments.iter().map(|s| crate::auth::decode_uri_component(s)).collect())
        .flatten();
    // decodeURIComponent throws for a broken escape: not found.
    let Some([machine, session_id]) = decoded.as_deref() else {
        return fail(404, "not found");
    };
    let (machine, session_id) = (machine.clone(), session_id.clone());
    let file = query_path(request.uri().query());
    if machine.is_empty() || file.is_empty() {
        return fail(400, "パスの指定が正しくありません。");
    }

    // What the file is now: the answer, and every part sent, is of that version of it.
    let (size, mtime, mime) = match relay::media(machine.clone(), session_id.clone(), file.clone(), 0, 0).await {
        MediaAnswer::Failed { status, error } => return fail(status, &error),
        MediaAnswer::Part { size, mtime, mime, .. } => (size, mtime, mime),
    };
    let etag = format!("\"{}-{}\"", base36(size), base36(mtime));
    let headers = request.headers();
    if matches(header_str(headers, header::IF_NONE_MATCH), &etag) {
        return Response::builder()
            .status(304)
            .header(header::ETAG, &etag)
            .header(header::CACHE_CONTROL, "private, no-cache")
            .body(Body::empty())
            .expect("a response");
    }
    // A Range with If-Range for another version of the file gets the whole file.
    let if_range = header_str(headers, header::IF_RANGE);
    let range = if if_range.is_none() || if_range == Some(etag.as_str()) {
        byte_range(header_str(headers, header::RANGE), size)
    } else {
        None
    };
    let (start, end, partial) = match range {
        Some(ByteRange::Unsatisfiable) => {
            return Response::builder()
                .status(416)
                .header(header::CONTENT_RANGE, format!("bytes */{size}"))
                .header(header::CONTENT_TYPE, "text/plain; charset=utf-8")
                .body(Body::from("range not satisfiable"))
                .expect("a response");
        }
        Some(ByteRange::Part(s, e)) => (s, e, true),
        None => (0, size - 1, false),
    };
    let basename = file.rsplit('/').next().unwrap_or_default();
    let mut response = Response::builder()
        .status(if partial {
            StatusCode::PARTIAL_CONTENT
        } else {
            StatusCode::OK
        })
        .header(header::CONTENT_TYPE, &mime)
        .header(header::ACCEPT_RANGES, "bytes")
        .header(header::ETAG, &etag)
        .header(header::LAST_MODIFIED, utc_string(mtime))
        // The file can change under the same path (Claude sends it again): the browser asks each time, by its ETag.
        .header(header::CACHE_CONTROL, "private, no-cache")
        .header(header::X_CONTENT_TYPE_OPTIONS, "nosniff")
        .header(
            header::CONTENT_DISPOSITION,
            format!("inline; filename*=UTF-8''{}", crate::js::encode_uri_component(basename)),
        );
    // Opened on its own, an SVG runs no script and loads nothing.
    if mime == "image/svg+xml" {
        response = response.header(
            header::CONTENT_SECURITY_POLICY,
            "default-src 'none'; style-src 'unsafe-inline'; sandbox",
        );
    }
    response = response.header(header::CONTENT_LENGTH, (end + 1 - start).to_string());
    if partial {
        response = response.header(header::CONTENT_RANGE, format!("bytes {start}-{end}/{size}"));
    }
    if method == Method::HEAD || end < start {
        return response.body(Body::empty()).expect("a response");
    }
    response
        .body(Body::from_stream(parts(
            machine, session_id, file, start, end, size, mtime,
        )))
        .expect("a response")
}

/// The parts of the file, each asked for while the one before is written; the body fails (the connection is cut) when
/// the file changed or went meanwhile: the browser must not get parts of two versions.
fn parts(
    machine: String,
    session_id: String,
    file: String,
    start: i64,
    end: i64,
    size: i64,
    mtime: i64,
) -> impl futures_util::Stream<Item = Result<Vec<u8>, std::io::Error>> {
    let ask = move |offset: i64| {
        let (machine, session_id, file) = (machine.clone(), session_id.clone(), file.clone());
        tokio::spawn(relay::media(
            machine,
            session_id,
            file,
            offset,
            MAX_MEDIA_PART.min(end + 1 - offset),
        ))
    };
    let first = ask(start);
    futures_util::stream::unfold(Some((start, first)), move |state| {
        let ask = ask.clone();
        async move {
            let (offset, next) = state?;
            if offset > end {
                return None;
            }
            let want = MAX_MEDIA_PART.min(end + 1 - offset);
            let got = next.await.unwrap_or(MediaAnswer::Failed {
                status: 500,
                error: String::new(),
            });
            let bytes = match got {
                MediaAnswer::Part {
                    size: s,
                    mtime: m,
                    bytes,
                    ..
                } if s == size && m == mtime && bytes.len() as i64 == want => bytes,
                _ => return Some((Err(std::io::Error::other("the file changed")), None)),
            };
            let offset = offset + want;
            let following = (offset <= end).then(|| ask(offset));
            Some((Ok(bytes), following.map(|n| (offset, n))))
        }
    })
}

#[cfg(test)]
mod tests {
    use super::*;

    #[test]
    fn ranges() {
        assert_eq!(byte_range(None, 10), None);
        assert_eq!(byte_range(Some("bytes=0-"), 10), Some(ByteRange::Part(0, 9)));
        assert_eq!(byte_range(Some(" Bytes = 2 - 4 "), 10), Some(ByteRange::Part(2, 4)));
        assert_eq!(byte_range(Some("bytes=-3"), 10), Some(ByteRange::Part(7, 9)));
        assert_eq!(byte_range(Some("bytes=-30"), 10), Some(ByteRange::Part(0, 9)));
        assert_eq!(byte_range(Some("bytes=-0"), 10), Some(ByteRange::Unsatisfiable));
        assert_eq!(byte_range(Some("bytes=10-"), 10), Some(ByteRange::Unsatisfiable));
        assert_eq!(byte_range(Some("bytes=5-2"), 10), None);
        assert_eq!(byte_range(Some("bytes=0-1,3-4"), 10), None);
        assert_eq!(byte_range(Some("bytes=-"), 10), None);
    }

    #[test]
    fn javascript_forms() {
        assert_eq!(base36(0), "0");
        assert_eq!(base36(1_796_083_200_000), "mx3xkao0");
        assert_eq!(utc_string(0), "Thu, 01 Jan 1970 00:00:00 GMT");
        assert!(matches(Some("W/\"a\", \"b\""), "\"a\""));
        assert_eq!(query_path(Some("x=1&path=%2Fa%20b+c.png")), "/a b c.png");
    }

    /// apps/hub/test/media.test.ts:194 (4rtofl/Gasho 3cbef57).
    #[test]
    fn byte_range_reads_one_range_several_or_one_it_does_not_understand_mean_the_whole_file() {
        use ByteRange::{Part, Unsatisfiable};
        assert_eq!(byte_range(Some("bytes=0-499"), 1000), Some(Part(0, 499)));
        assert_eq!(byte_range(Some("bytes=500-"), 1000), Some(Part(500, 999)));
        assert_eq!(byte_range(Some("bytes=900-2000"), 1000), Some(Part(900, 999)));
        assert_eq!(byte_range(Some("bytes=-100"), 1000), Some(Part(900, 999)));
        assert_eq!(byte_range(Some("bytes=-2000"), 1000), Some(Part(0, 999)));
        assert_eq!(byte_range(Some("bytes=1000-"), 1000), Some(Unsatisfiable));
        assert_eq!(byte_range(Some("bytes=-0"), 1000), Some(Unsatisfiable));
        assert_eq!(byte_range(Some("bytes=0-"), 0), Some(Unsatisfiable));
        assert_eq!(byte_range(None, 1000), None);
        assert_eq!(byte_range(Some("bytes=0-1,5-6"), 1000), None);
        assert_eq!(byte_range(Some("bytes=5-1"), 1000), None);
        assert_eq!(byte_range(Some("items=0-1"), 1000), None);
        assert_eq!(byte_range(Some("bytes=-"), 1000), None);
    }
}
