//! Reads a plugin's release file (`<id>-<version>.tgz`: the files of its dist/, as a gzip'd tar) without unpacking
//! anything that must not be (tar.ts of the TypeScript gasho-hub, 4rtofl/Gasho 3cbef57; docs/plugins.md, 安全): an
//! archive with an absolute path, "..", a link, or anything but files and folders is refused as a whole, and so is one
//! bigger than the limits. Nothing is written here; the caller writes the files it gets back.
use std::collections::HashSet;
use std::io::Read;

const BLOCK: usize = 512;

/// The limits of what a .tgz may hold.
pub struct Limits {
    /// The files' bytes, in all.
    pub max_bytes: u64,
    pub max_files: usize,
}

/// The files (relative, "/"-separated) and folders of an archive.
pub struct Archive {
    pub files: Vec<(String, Vec<u8>)>,
    pub dirs: Vec<String>,
}

/// A NUL-terminated string field of a header.
fn field(h: &[u8], start: usize, length: usize) -> String {
    let raw = &h[start..start + length];
    let end = raw.iter().position(|b| *b == 0).unwrap_or(length);
    String::from_utf8_lossy(&raw[..end]).into_owned()
}

/// An octal number field of a header: `None` when it is not one, `u64::MAX` for base 256 (refused as too big anyway).
fn octal(h: &[u8], start: usize, length: usize) -> Option<u64> {
    if h[start] & 0x80 != 0 {
        return Some(u64::MAX);
    }
    let text = field(h, start, length);
    let text = text.trim();
    if !text.bytes().all(|c| (b'0'..=b'7').contains(&c)) {
        return None;
    }
    if text.is_empty() {
        Some(0)
    } else {
        u64::from_str_radix(text, 8).ok()
    }
}

fn checksum_ok(h: &[u8]) -> bool {
    let want = octal(h, 148, 8);
    let sum: u64 = h
        .iter()
        .enumerate()
        .map(|(i, b)| if (148..156).contains(&i) { 0x20 } else { u64::from(*b) })
        .sum();
    want == Some(sum)
}

fn broken() -> String {
    "アーカイブが壊れています。".into()
}

/// The records of a pax extended header ("<length> <key>=<value>\n").
fn pax_records(data: &[u8]) -> Result<Vec<(String, String)>, String> {
    let mut out = Vec::new();
    let mut i = 0;
    while i < data.len() {
        let Some(space) = data[i..].iter().position(|b| *b == b' ').map(|p| p + i) else {
            break;
        };
        let length: usize = std::str::from_utf8(&data[i..space])
            .ok()
            .and_then(|s| s.parse().ok())
            .filter(|l| *l > 0)
            .ok_or_else(broken)?;
        if i + length > data.len() || space + 1 > i + length - 1 {
            return Err(broken());
        }
        let record = String::from_utf8_lossy(&data[space + 1..i + length - 1]).into_owned();
        if let Some(eq) = record.find('=').filter(|e| *e > 0) {
            out.push((record[..eq].to_owned(), record[eq + 1..].to_owned()));
        }
        i += length;
    }
    Ok(out)
}

/// A path of the archive as a relative path ("./web.js" → "web.js"); "" for the archive's top folder itself; `None`
/// for one that must not be unpacked (absolute, with "..", or otherwise odd).
pub fn entry_path(raw: &str) -> Option<String> {
    let mut p = raw;
    while let Some(rest) = p.strip_prefix("./") {
        p = rest;
    }
    let p = p.strip_suffix('/').unwrap_or(p);
    if p.is_empty() || p == "." {
        return Some(String::new());
    }
    if p.starts_with('/') || p.contains('\\') || p.contains('\0') || crate::js::len(p) > 300 {
        return None;
    }
    p.split('/')
        .all(|s| !s.is_empty() && s != "." && s != "..")
        .then(|| p.to_owned())
}

/// The files and folders of a .tgz; the reason (in words for the plugins screen) when it is refused.
pub fn read_tgz(gz: &[u8], limits: &Limits) -> Result<Archive, String> {
    let too_big = || format!("展開すると大きすぎます（{}MB まで）。", limits.max_bytes / 1024 / 1024);
    // Headers and padding take at most 1 KB per entry on top of the files.
    let max_out = limits.max_bytes + ((limits.max_files as u64) + 16) * 2 * BLOCK as u64 + 64 * 1024;
    let mut tar = Vec::new();
    let mut decoder = flate2::read::GzDecoder::new(gz).take(max_out + 1);
    decoder
        .read_to_end(&mut tar)
        .map_err(|_| "gzip のファイルとして読めません。".to_owned())?;
    if tar.len() as u64 > max_out {
        return Err(too_big());
    }
    let mut files: Vec<(String, Vec<u8>)> = Vec::new();
    let mut dirs: Vec<String> = Vec::new();
    let mut seen: HashSet<String> = HashSet::new();
    let mut bytes = 0u64;
    // A pax header ("x") or a GNU long name ("L") names the entry after it.
    let mut next_path: Option<String> = None;
    let mut next_size: Option<Option<u64>> = None;
    let mut offset = 0;
    let mut ended = false;
    while offset + BLOCK <= tar.len() {
        let h = &tar[offset..offset + BLOCK];
        if h.iter().all(|b| *b == 0) {
            ended = true;
            break;
        }
        if !checksum_ok(h) {
            return Err("アーカイブが壊れています（ヘッダーの検査に合いません）。".into());
        }
        let kind = h[156];
        let mut size = octal(h, 124, 12);
        if let Some(s) = next_size.filter(|_| kind == b'0' || kind == 0) {
            size = s;
        }
        let Some(size) = size else {
            return Err("アーカイブが壊れています（大きさが読めません）。".into());
        };
        if size > limits.max_bytes {
            return Err(too_big());
        }
        let size = usize::try_from(size).map_err(|_| too_big())?;
        let start = offset + BLOCK;
        let end = start + size;
        if end > tar.len() {
            return Err("アーカイブが途中で切れています。".into());
        }
        let data = &tar[start..end];
        offset = start + size.div_ceil(BLOCK) * BLOCK;

        match kind {
            b'x' => {
                for (k, v) in pax_records(data)? {
                    if k == "path" {
                        next_path = Some(v);
                    } else if k == "size" {
                        next_size = Some(v.parse::<u64>().ok());
                    }
                }
                continue;
            }
            // A pax global header: comments and the like.
            b'g' => continue,
            b'L' => {
                next_path = Some(String::from_utf8_lossy(data).trim_end_matches('\0').to_owned());
                continue;
            }
            _ => {}
        }
        let prefix = if field(h, 257, 6).starts_with("ustar") {
            field(h, 345, 155)
        } else {
            String::new()
        };
        let name = next_path.take().unwrap_or_else(|| {
            if prefix.is_empty() {
                field(h, 0, 100)
            } else {
                format!("{prefix}/{}", field(h, 0, 100))
            }
        });
        next_size = None;
        let Some(rel) = entry_path(&name) else {
            return Err(format!(
                "展開できないパスがあります（{}）。",
                crate::js::js_slice(&name, 100)
            ));
        };
        if kind == b'5' {
            if !rel.is_empty() && seen.insert(rel.clone()) {
                dirs.push(rel);
            }
            continue;
        }
        if kind != b'0' && kind != 0 {
            let what = if kind == b'1' || kind == b'2' {
                "リンク"
            } else {
                "ふつうのファイルとフォルダーでないもの"
            };
            return Err(format!(
                "アーカイブに{what}があります（{}）。",
                crate::js::js_slice(&name, 100)
            ));
        }
        if rel.is_empty() {
            return Err("アーカイブのファイルの名前が空です。".into());
        }
        if !seen.insert(rel.clone()) {
            return Err(format!("同じパスが2回あります（{rel}）。"));
        }
        bytes += size as u64;
        if bytes > limits.max_bytes {
            return Err(too_big());
        }
        if files.len() >= limits.max_files {
            return Err(format!("ファイルが多すぎます（{}個まで）。", limits.max_files));
        }
        files.push((rel, data.to_vec()));
    }
    if !ended && files.is_empty() && dirs.is_empty() {
        return Err("tar のファイルとして読めません。".into());
    }
    // A file cannot also be a folder ("a" and "a/b").
    let file_paths: HashSet<&str> = files.iter().map(|(p, _)| p.as_str()).collect();
    for p in files.iter().map(|(p, _)| p).chain(dirs.iter()) {
        let parts: Vec<&str> = p.split('/').collect();
        for i in 1..parts.len() {
            let parent = parts[..i].join("/");
            if file_paths.contains(parent.as_str()) {
                return Err(format!("ファイルとフォルダーが同じ名前です（{parent}）。"));
            }
        }
    }
    if let Some(d) = dirs.iter().find(|d| file_paths.contains(d.as_str())) {
        return Err(format!("ファイルとフォルダーが同じ名前です（{d}）。"));
    }
    Ok(Archive { files, dirs })
}

#[cfg(test)]
mod tests {
    use super::*;

    fn header(name: &str, kind: u8, size: usize) -> Vec<u8> {
        let mut h = vec![0u8; BLOCK];
        h[..name.len()].copy_from_slice(name.as_bytes());
        h[100..107].copy_from_slice(b"0000644");
        h[124..135].copy_from_slice(format!("{size:011o}").as_bytes());
        h[156] = kind;
        h[257..262].copy_from_slice(b"ustar");
        let sum: u64 = h
            .iter()
            .enumerate()
            .map(|(i, b)| if (148..156).contains(&i) { 0x20 } else { u64::from(*b) })
            .sum();
        h[148..155].copy_from_slice(format!("{sum:06o}\0").as_bytes());
        h
    }

    fn tgz(entries: &[(&str, u8, &[u8])]) -> Vec<u8> {
        use std::io::Write;
        let mut tar = Vec::new();
        for (name, kind, data) in entries {
            tar.extend(header(name, *kind, data.len()));
            tar.extend_from_slice(data);
            tar.resize(tar.len().div_ceil(BLOCK) * BLOCK, 0);
        }
        tar.extend(vec![0u8; BLOCK * 2]);
        let mut gz = flate2::write::GzEncoder::new(Vec::new(), flate2::Compression::default());
        gz.write_all(&tar).unwrap();
        gz.finish().unwrap()
    }

    #[test]
    fn files_and_folders_are_read_and_links_refused() {
        let limits = Limits {
            max_bytes: 1000,
            max_files: 10,
        };
        let a = read_tgz(
            &tgz(&[("./", b'5', b""), ("./assets/", b'5', b""), ("./web.js", b'0', b"hi")]),
            &limits,
        )
        .unwrap();
        assert_eq!(a.dirs, vec!["assets"]);
        assert_eq!(a.files, vec![("web.js".to_owned(), b"hi".to_vec())]);
        assert_eq!(
            read_tgz(&tgz(&[("x", b'2', b"")]), &limits).err().unwrap(),
            "アーカイブにリンクがあります（x）。"
        );
        assert_eq!(
            read_tgz(&tgz(&[("../x", b'0', b"")]), &limits).err().unwrap(),
            "展開できないパスがあります（../x）。"
        );
        assert_eq!(
            read_tgz(b"nope", &limits).err().unwrap(),
            "gzip のファイルとして読めません。"
        );
        assert_eq!(
            read_tgz(&tgz(&[("a", b'0', b"1"), ("a/b", b'0', b"2")]), &limits)
                .err()
                .unwrap(),
            "ファイルとフォルダーが同じ名前です（a）。"
        );
    }

    fn pax(records: &[(&str, &str)]) -> Vec<u8> {
        let mut out = String::new();
        for (k, v) in records {
            let body = format!(" {k}={v}\n");
            let mut n = body.len() + 1;
            while format!("{n}{body}").len() != n {
                n = format!("{n}{body}").len();
            }
            out.push_str(&format!("{n}{body}"));
        }
        out.into_bytes()
    }

    fn refused(gz: &[u8]) -> String {
        read_tgz(gz, &LIMITS).err().unwrap_or_default()
    }

    const LIMITS: Limits = Limits {
        max_bytes: 1024 * 1024,
        max_files: 50,
    };

    /// apps/hub/test/catalog.test.ts:61 (4rtofl/Gasho 3cbef57).
    #[test]
    fn read_tgz_reads_files_and_folders_and_refuses_links_odd_paths_and_archives_over_the_limits() {
        let a = read_tgz(
            &tgz(&[
                ("./", b'5', b""),
                ("./assets/", b'5', b""),
                ("./web.js", b'0', b"export {}"),
                ("./assets/a.js", b'0', b"a"),
            ]),
            &LIMITS,
        )
        .unwrap();
        assert_eq!(a.dirs, ["assets"]);
        assert_eq!(
            a.files,
            [
                ("web.js".to_owned(), b"export {}".to_vec()),
                ("assets/a.js".to_owned(), b"a".to_vec())
            ]
        );
        // A long name in a pax header.
        let long = format!("{}/x.js", "d".repeat(120));
        let records = pax(&[("path", &long)]);
        let a = read_tgz(&tgz(&[("PaxHeader", b'x', &records), ("short", b'0', b"x")]), &LIMITS).unwrap();
        assert_eq!(a.files[0].0, long);

        let has = |gz: Vec<u8>, part: &str| {
            let said = refused(&gz);
            assert!(said.contains(part), "{said:?} should say {part:?}");
        };
        has(tgz(&[("/etc/passwd", b'0', b"x")]), "パス");
        has(tgz(&[("../up.js", b'0', b"x")]), "パス");
        has(tgz(&[("a/../../b", b'0', b"x")]), "パス");
        has(tgz(&[("link", b'2', b"")]), "リンク");
        has(tgz(&[("hard", b'1', b"")]), "リンク");
        has(tgz(&[("fifo", b'6', b"")]), "ふつうのファイル");
        has(tgz(&[("a.js", b'0', b"1"), ("a.js", b'0', b"2")]), "2回");
        has(tgz(&[("a", b'0', b"1"), ("a/b", b'0', b"2")]), "同じ名前");
        let big = vec![0u8; usize::try_from(LIMITS.max_bytes).unwrap() + 1];
        has(tgz(&[("big", b'0', &big)]), "大きすぎ");
        let names: Vec<String> = (0..=LIMITS.max_files).map(|i| format!("f{i}")).collect();
        let many: Vec<(&str, u8, &[u8])> = names.iter().map(|n| (n.as_str(), b'0', b"x".as_slice())).collect();
        has(tgz(&many), "多すぎ");
        has(b"not gzip".to_vec(), "gzip");
        // The checksum no longer fits.
        let mut broken = header("a.js", b'0', 1);
        broken[0] = b'b';
        broken.extend(vec![0u8; BLOCK * 3]);
        let mut gz = flate2::write::GzEncoder::new(Vec::new(), flate2::Compression::default());
        std::io::Write::write_all(&mut gz, &broken).unwrap();
        has(gz.finish().unwrap(), "壊れて");
    }

    /// apps/hub/test/catalog.test.ts:91 (4rtofl/Gasho 3cbef57): what tar makes of a dist folder. Skipped without tar.
    #[test]
    fn read_tgz_reads_what_tar_makes_of_a_dist_folder() {
        if std::process::Command::new("tar").arg("--version").output().is_err() {
            eprintln!("no tar: skipped");
            return;
        }
        let dir = std::env::temp_dir().join(format!("gasho-tar-{}", std::process::id()));
        let _ = std::fs::remove_dir_all(&dir);
        let long = format!("{}.js", "n".repeat(110));
        std::fs::create_dir_all(dir.join("dist").join("assets")).unwrap();
        std::fs::write(dir.join("dist").join("gasho-plugin.json"), "{}").unwrap();
        std::fs::write(dir.join("dist").join("assets").join(&long), "chunk").unwrap();
        let out = dir.join("p.tgz");
        // Without COPYFILE_DISABLE, macOS's tar adds the files' extended attributes as "._" files.
        let made = std::process::Command::new("tar")
            .arg("-czf")
            .arg(&out)
            .arg("-C")
            .arg(dir.join("dist"))
            .arg(".")
            .env("COPYFILE_DISABLE", "1")
            .status()
            .unwrap();
        assert!(made.success());
        let archive = read_tgz(&std::fs::read(&out).unwrap(), &LIMITS).unwrap();
        let _ = std::fs::remove_dir_all(&dir);
        let mut files: Vec<String> = archive.files.into_iter().map(|(p, _)| p).collect();
        files.sort();
        assert_eq!(files, [format!("assets/{long}"), "gasho-plugin.json".to_owned()]);
    }
}
