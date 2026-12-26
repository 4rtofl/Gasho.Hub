// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package tgz reads a plugin's release file (<id>-<version>.tgz: the files of its dist/, as a gzip'd tar) without
// unpacking anything that must not be: tar.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57;
// docs/plugins.md, 安全) and src/tar.rs of the Rust one. An archive with an absolute path, "..", a link, or anything but
// files and folders is refused as a whole, and so is one bigger than the limits. Nothing is written here; the caller
// writes the files it gets back.
package tgz

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"io"
	"strconv"
	"strings"
	"unicode/utf16"
)

const block = 512

// Limits are what a .tgz may hold.
type Limits struct {
	// MaxBytes is the files' bytes, in all.
	MaxBytes int64
	MaxFiles int
}

// File is a file of an archive: its path, relative and "/"-separated, and its bytes.
type File struct {
	Path string
	Data []byte
}

// Archive is the files and folders of an archive, in its order.
type Archive struct {
	Files []File
	Dirs  []string
}

// lossy is String::from_utf8_lossy: bytes that are not UTF-8 become U+FFFD.
func lossy(b []byte) string { return strings.ToValidUTF8(string(b), "�") }

// field is a NUL-terminated string field of a header.
func field(h []byte, start, length int) string {
	raw := h[start : start+length]
	if i := bytes.IndexByte(raw, 0); i >= 0 {
		raw = raw[:i]
	}
	return lossy(raw)
}

// octal is an octal number field of a header: false when it is not one, the largest number for base 256 (refused as
// too big anyway).
func octal(h []byte, start, length int) (uint64, bool) {
	if h[start]&0x80 != 0 {
		return ^uint64(0), true
	}
	text := strings.TrimSpace(field(h, start, length))
	for i := 0; i < len(text); i++ {
		if text[i] < '0' || text[i] > '7' {
			return 0, false
		}
	}
	if text == "" {
		return 0, true
	}
	n, err := strconv.ParseUint(text, 8, 64)
	return n, err == nil
}

func checksumOK(h []byte) bool {
	want, ok := octal(h, 148, 8)
	var sum uint64
	for i, b := range h {
		if i >= 148 && i < 156 {
			sum += 0x20
		} else {
			sum += uint64(b)
		}
	}
	return ok && want == sum
}

const broken = "アーカイブが壊れています。"

type record struct{ key, value string }

// paxRecords is the records of a pax extended header ("<length> <key>=<value>\n").
func paxRecords(data []byte) ([]record, error) {
	var out []record
	i := 0
	for i < len(data) {
		sp := bytes.IndexByte(data[i:], ' ')
		if sp < 0 {
			break
		}
		space := i + sp
		length, err := strconv.ParseUint(string(data[i:space]), 10, 64)
		if err != nil || length == 0 || length > uint64(len(data)) {
			return nil, fmt.Errorf("%s", broken)
		}
		end := i + int(length)
		if end > len(data) || space+1 > end-1 {
			return nil, fmt.Errorf("%s", broken)
		}
		r := lossy(data[space+1 : end-1])
		if eq := strings.IndexByte(r, '='); eq > 0 {
			out = append(out, record{r[:eq], r[eq+1:]})
		}
		i = end
	}
	return out, nil
}

func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// jsSlice is JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		units += utf16.RuneLen(r)
		if units > n {
			return s[:i]
		}
	}
	return s
}

// EntryPath is a path of the archive as a relative path ("./hub.wasm" is "hub.wasm"); "" for the archive's top folder
// itself; false for one that must not be unpacked (absolute, with "..", or otherwise odd).
func EntryPath(raw string) (string, bool) {
	p := raw
	for strings.HasPrefix(p, "./") {
		p = p[2:]
	}
	p = strings.TrimSuffix(p, "/")
	if p == "" || p == "." {
		return "", true
	}
	if strings.HasPrefix(p, "/") || strings.ContainsAny(p, "\\\x00") || jsLen(p) > 300 {
		return "", false
	}
	for s := range strings.SplitSeq(p, "/") {
		if s == "" || s == "." || s == ".." {
			return "", false
		}
	}
	return p, true
}

// Read is the files and folders of a .tgz; the error (in words for the plugins screen) says why it is refused.
func Read(gz []byte, limits Limits) (Archive, error) {
	tooBig := func() error {
		return fmt.Errorf("展開すると大きすぎます（%dMB まで）。", limits.MaxBytes/1024/1024)
	}
	// Headers and padding take at most 1 KB per entry on top of the files.
	maxOut := limits.MaxBytes + (int64(limits.MaxFiles)+16)*2*block + 64*1024
	zr, err := gzip.NewReader(bytes.NewReader(gz))
	if err != nil {
		return Archive{}, fmt.Errorf("gzip のファイルとして読めません。")
	}
	// Only the first member, as flate2's GzDecoder of the Rust gasho-hub reads it.
	zr.Multistream(false)
	tar, err := io.ReadAll(io.LimitReader(zr, maxOut+1))
	if err != nil {
		return Archive{}, fmt.Errorf("gzip のファイルとして読めません。")
	}
	if int64(len(tar)) > maxOut {
		return Archive{}, tooBig()
	}
	var out Archive
	seen := map[string]bool{}
	var total uint64
	// A pax header ("x") or a GNU long name ("L") names the entry after it.
	nextPath, hasNextPath := "", false
	var nextSize *uint64
	nextSizeBad, hasNextSize := false, false
	ended := false
	offset := 0
	for offset+block <= len(tar) {
		h := tar[offset : offset+block]
		if bytes.Count(h, []byte{0}) == block {
			ended = true
			break
		}
		if !checksumOK(h) {
			return Archive{}, fmt.Errorf("アーカイブが壊れています（ヘッダーの検査に合いません）。")
		}
		kind := h[156]
		size, sizeOK := octal(h, 124, 12)
		if hasNextSize && (kind == '0' || kind == 0) {
			if nextSizeBad {
				sizeOK = false
			} else {
				size, sizeOK = *nextSize, true
			}
		}
		if !sizeOK {
			return Archive{}, fmt.Errorf("アーカイブが壊れています（大きさが読めません）。")
		}
		if size > uint64(limits.MaxBytes) {
			return Archive{}, tooBig()
		}
		start := offset + block
		end := start + int(size)
		if end > len(tar) {
			return Archive{}, fmt.Errorf("アーカイブが途中で切れています。")
		}
		data := tar[start:end]
		offset = start + (int(size)+block-1)/block*block

		switch kind {
		case 'x':
			records, err := paxRecords(data)
			if err != nil {
				return Archive{}, err
			}
			for _, r := range records {
				switch r.key {
				case "path":
					nextPath, hasNextPath = r.value, true
				case "size":
					n, err := strconv.ParseUint(r.value, 10, 64)
					nextSize, nextSizeBad, hasNextSize = &n, err != nil, true
				}
			}
			continue
		case 'g':
			// A pax global header: comments and the like.
			continue
		case 'L':
			nextPath, hasNextPath = strings.TrimRight(lossy(data), "\x00"), true
			continue
		}
		name := nextPath
		if !hasNextPath {
			prefix := ""
			if strings.HasPrefix(field(h, 257, 6), "ustar") {
				prefix = field(h, 345, 155)
			}
			name = field(h, 0, 100)
			if prefix != "" {
				name = prefix + "/" + name
			}
		}
		nextPath, hasNextPath = "", false
		nextSize, nextSizeBad, hasNextSize = nil, false, false
		rel, ok := EntryPath(name)
		if !ok {
			return Archive{}, fmt.Errorf("展開できないパスがあります（%s）。", jsSlice(name, 100))
		}
		if kind == '5' {
			if rel != "" && !seen[rel] {
				seen[rel] = true
				out.Dirs = append(out.Dirs, rel)
			}
			continue
		}
		if kind != '0' && kind != 0 {
			what := "ふつうのファイルとフォルダーでないもの"
			if kind == '1' || kind == '2' {
				what = "リンク"
			}
			return Archive{}, fmt.Errorf("アーカイブに%sがあります（%s）。", what, jsSlice(name, 100))
		}
		if rel == "" {
			return Archive{}, fmt.Errorf("アーカイブのファイルの名前が空です。")
		}
		if seen[rel] {
			return Archive{}, fmt.Errorf("同じパスが2回あります（%s）。", rel)
		}
		seen[rel] = true
		total += size
		if total > uint64(limits.MaxBytes) {
			return Archive{}, tooBig()
		}
		if len(out.Files) >= limits.MaxFiles {
			return Archive{}, fmt.Errorf("ファイルが多すぎます（%d個まで）。", limits.MaxFiles)
		}
		out.Files = append(out.Files, File{rel, bytes.Clone(data)})
	}
	if !ended && len(out.Files) == 0 && len(out.Dirs) == 0 {
		return Archive{}, fmt.Errorf("tar のファイルとして読めません。")
	}
	// A file cannot also be a folder ("a" and "a/b").
	files := map[string]bool{}
	for _, f := range out.Files {
		files[f.Path] = true
	}
	paths := make([]string, 0, len(out.Files)+len(out.Dirs))
	for _, f := range out.Files {
		paths = append(paths, f.Path)
	}
	paths = append(paths, out.Dirs...)
	for _, p := range paths {
		parts := strings.Split(p, "/")
		for i := 1; i < len(parts); i++ {
			if parent := strings.Join(parts[:i], "/"); files[parent] {
				return Archive{}, fmt.Errorf("ファイルとフォルダーが同じ名前です（%s）。", parent)
			}
		}
	}
	for _, d := range out.Dirs {
		if files[d] {
			return Archive{}, fmt.Errorf("ファイルとフォルダーが同じ名前です（%s）。", d)
		}
	}
	return out, nil
}
