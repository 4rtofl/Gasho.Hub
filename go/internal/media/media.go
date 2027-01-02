// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package media serves the files Claude sends to the person in a session (Claude Code's SendUserFile) to registered
// browsers over HTTP, as media.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and src/media.rs of the
// Rust one do: GET /media/<machine>/<session>?path=<the file's path on the working server>[&download=1]. An image or a
// video is shown in the browser (inline); any other file, and any file with download=1 (as application/octet-stream),
// is saved (attachment), so that no HTML or other page of a session runs on gasho-hub's origin (4rtofl/Gasho.Epic#73).
// The Gasho server asks the working server for the file part by part (the relay's media.get), as the browser reads it,
// and answers Range requests: a video then starts to play at once and can be sought, and Safari plays a video only from
// a server that answers them.
//
// The parts come from a working server, not from a file here, so http.ServeContent (package files) is not used: the
// Range header is read as the TypeScript gasho-hub reads it (byteRange), and several ranges get the whole file.
package media

import (
	"context"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// Read reads length bytes of a file from offset (relay.Hub.Media).
type Read func(machine, sessionID, file string, offset, length int64) relay.MediaAnswer

// Media serves /media/ and hands any other path to Next.
type Media struct {
	// Ctx reaches hub.db (the application's context), to know the browser of a request's cookie.
	Ctx  context.Context
	Read Read
	Next http.Handler
}

// ServeHTTP answers /media/… for a registered browser.
func (m *Media) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	pathname := r.URL.EscapedPath()
	if !strings.HasPrefix(pathname, "/media/") {
		m.Next.ServeHTTP(w, r)
		return
	}
	if registered(m.Ctx, w, r) {
		m.serve(w, r, pathname)
	}
}

// registered is whether a request is of a registered browser, by its cookie; it is answered when it is not.
func registered(ctx context.Context, w http.ResponseWriter, r *http.Request) bool {
	var device *store.Device
	var err error
	if id, token, ok := auth.ParseDeviceCookie(r.Header.Get("Cookie")); ok {
		device, err = store.VerifyDevice(ctx, id, token, store.Browser)
	}
	if err != nil {
		hublog.Errorf("cannot check the cookie: %v", err)
		files.Text(w, http.StatusInternalServerError, "internal error")
		return false
	}
	if device == nil {
		hublog.Refused(r.RemoteAddr, "a request for a file", "this browser is not registered")
		files.Text(w, http.StatusUnauthorized, "this browser is not registered")
		return false
	}
	return true
}

func fail(w http.ResponseWriter, status int, e string) {
	w.Header().Set("Cache-Control", "no-store")
	files.Text(w, status, e)
}

// serve answers GET (and HEAD) /media/<machine>/<session>?path=…[&download=1]: the file, whole or the range asked for,
// read from the working server part by part. The working server reads only files that the session's conversation sent;
// the type it gives is the only one answered with.
func (m *Media) serve(w http.ResponseWriter, r *http.Request, pathname string) {
	head := r.Method == http.MethodHead
	if r.Method != http.MethodGet && !head {
		w.Header().Set("Allow", "GET, HEAD")
		files.Text(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := strings.Split(pathname[len("/media/"):], "/")
	if len(segments) != 2 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	// decodeURIComponent throws for a broken escape: not found.
	machine, ok1 := auth.DecodeURIComponent(segments[0])
	sessionID, ok2 := auth.DecodeURIComponent(segments[1])
	if !ok1 || !ok2 {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	file, _ := queryParam(r.URL.RawQuery, "path")
	value, given := queryParam(r.URL.RawQuery, "download")
	download := given && value != "0"
	if machine == "" || file == "" {
		fail(w, http.StatusBadRequest, "パスの指定が正しくありません。")
		return
	}

	// What the file is now: the answer, and every part sent, is of that version of it.
	now := m.Read(machine, sessionID, file, 0, 0)
	if now.Failed() {
		fail(w, now.Status, now.Error)
		return
	}
	size, mtime, mime := now.Size, now.Mtime, now.Mime
	etag := `"` + strconv.FormatInt(size, 36) + "-" + strconv.FormatInt(mtime, 36) + `"`
	h := w.Header()
	if matches(r.Header.Values("If-None-Match"), etag) {
		h.Set("ETag", etag)
		h.Set("Cache-Control", "private, no-cache")
		w.WriteHeader(http.StatusNotModified)
		return
	}
	// A Range with If-Range for another version of the file gets the whole file.
	rng := whole
	var start, end int64
	if ifRange, given := header(r, "If-Range"); !given || ifRange == etag {
		if value, given := header(r, "Range"); given {
			rng, start, end = byteRange(value, size)
		}
	}
	switch rng {
	case unsatisfiable:
		h.Set("Content-Range", "bytes */"+strconv.FormatInt(size, 10))
		files.Text(w, http.StatusRequestedRangeNotSatisfiable, "range not satisfiable")
		return
	case whole:
		start, end = 0, size-1
	}
	if download {
		// Asked to be saved: WebKit takes an image or a video to its URL despite attachment, unless it is untyped
		// (4rtofl/Gasho.Web#59).
		h.Set("Content-Type", "application/octet-stream")
	} else {
		h.Set("Content-Type", mime)
	}
	h.Set("Accept-Ranges", "bytes")
	h.Set("ETag", etag)
	h.Set("Last-Modified", utcString(mtime))
	// The file can change under the same path (Claude sends it again): the browser asks each time, by its ETag.
	h.Set("Cache-Control", "private, no-cache")
	h.Set("X-Content-Type-Options", "nosniff")
	disposition := "inline"
	if download || !shown(mime) {
		disposition = "attachment"
	}
	h.Set("Content-Disposition", disposition+"; filename*=UTF-8''"+encodeURIComponent(file[strings.LastIndexByte(file, '/')+1:]))
	switch {
	case mime == "image/svg+xml":
		// Opened on its own, an SVG runs no script and loads nothing.
		h.Set("Content-Security-Policy", "default-src 'none'; style-src 'unsafe-inline'; sandbox")
	case disposition == "attachment":
		// A file to be saved, should a browser open it all the same, runs nothing either.
		h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	}
	h.Set("Content-Length", strconv.FormatInt(end+1-start, 10))
	status := http.StatusOK
	if rng == part {
		h.Set("Content-Range", "bytes "+strconv.FormatInt(start, 10)+"-"+strconv.FormatInt(end, 10)+"/"+strconv.FormatInt(size, 10))
		status = http.StatusPartialContent
	}
	w.WriteHeader(status)
	if head || end < start {
		return
	}
	send(w, start, end, func(offset, length int64) relay.MediaAnswer {
		return m.Read(machine, sessionID, file, offset, length)
	}, func(a relay.MediaAnswer) bool { return a.Size == size && a.Mtime == mtime })
}

// shown is whether a file of the type is shown in the browser (an image or a video); any other is saved. The type is
// the working server's (lower case), which gives application/octet-stream for a file that is neither.
func shown(mime string) bool {
	return strings.HasPrefix(mime, "image/") || strings.HasPrefix(mime, "video/")
}

// send writes the parts of a file from start to end (included), each asked for while the one before is written. The
// response is cut off (the connection is closed) when the file changed (same says it did not) or went meanwhile: the
// browser must not get parts of two versions.
func send(w http.ResponseWriter, start, end int64, read func(offset, length int64) relay.MediaAnswer, same func(relay.MediaAnswer) bool) {
	ask := func(offset int64) <-chan relay.MediaAnswer {
		answer := make(chan relay.MediaAnswer, 1)
		hublog.Go(func() { answer <- read(offset, min(relay.MaxMediaPart, end+1-offset)) })
		return answer
	}
	next := ask(start)
	for offset := start; offset <= end; {
		want := min(relay.MaxMediaPart, end+1-offset)
		got := <-next
		if got.Failed() || !same(got) || int64(len(got.Bytes)) != want {
			panic(http.ErrAbortHandler)
		}
		offset += want
		if offset <= end {
			next = ask(offset)
		}
		if _, err := w.Write(got.Bytes); err != nil {
			// The browser is gone; the part asked for ahead is answered to no one.
			return
		}
	}
}

// header is a request's header, and whether it has one.
func header(r *http.Request, name string) (string, bool) {
	v := r.Header.Values(name)
	if len(v) == 0 {
		return "", false
	}
	return strings.Join(v, ", "), true
}

type rangeKind int

const (
	whole rangeKind = iota
	part
	unsatisfiable
)

// maxSafe is Number.MAX_SAFE_INTEGER.
const maxSafe = 9_007_199_254_740_991

// byteRange is the bytes a Range header asks for, of a file of size bytes ([start, end], end included): unsatisfiable
// when the file has none of them, whole when the whole file is to be sent (a Range that is not understood, or several
// ranges, which a server may answer with the whole file). /^\s*bytes\s*=\s*(\d*)\s*-\s*(\d*)\s*$/i.
func byteRange(value string, size int64) (rangeKind, int64, int64) {
	h := strings.TrimFunc(value, isJSSpace)
	if len(h) < 5 || !strings.EqualFold(h[:5], "bytes") {
		return whole, 0, 0
	}
	rest, ok := strings.CutPrefix(strings.TrimLeftFunc(h[5:], isJSSpace), "=")
	if !ok {
		return whole, 0, 0
	}
	from, to, ok := strings.Cut(rest, "-")
	if !ok {
		return whole, 0, 0
	}
	from, to = strings.TrimFunc(from, isJSSpace), strings.TrimFunc(to, isJSSpace)
	if !digits(from) || !digits(to) {
		return whole, 0, 0
	}
	// JavaScript's Number() of a long string of digits: past what an int64 holds is past the safe integers too.
	number := func(s string) int64 {
		n, err := strconv.ParseInt(s, 10, 64)
		if err != nil {
			return 1<<63 - 1
		}
		return n
	}
	switch {
	case from == "" && to == "":
		return whole, 0, 0
	case from == "":
		// The last `to` bytes.
		n := number(to)
		if n == 0 || size == 0 {
			return unsatisfiable, 0, 0
		}
		return part, max(size-min(n, size), 0), size - 1
	}
	start := number(from)
	last := int64(maxSafe)
	if to != "" {
		last = number(to)
	}
	if start > maxSafe || last > maxSafe || last < start {
		return whole, 0, 0
	}
	if start >= size {
		return unsatisfiable, 0, 0
	}
	return part, start, min(last, size-1)
}

func digits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// isJSSpace is \s of a JavaScript regular expression.
func isJSSpace(r rune) bool {
	switch r {
	case '\t', '\n', '\v', '\f', '\r', ' ', 0xa0, 0x1680, 0x2028, 0x2029, 0x202f, 0x205f, 0x3000, 0xfeff:
		return true
	}
	return r >= 0x2000 && r <= 0x200a
}

// matches is whether If-None-Match headers name etag (or any).
func matches(values []string, etag string) bool {
	for _, v := range values {
		for t := range strings.SplitSeq(v, ",") {
			tag := strings.TrimSpace(t)
			if tag == "*" || tag == etag || tag == "W/"+etag {
				return true
			}
		}
	}
	return false
}

// maxDate is the most milliseconds a JavaScript Date holds.
const maxDate = 8_640_000_000_000_000

// utcString is JavaScript's toUTCString of a time in milliseconds.
func utcString(ms int64) string {
	if ms > maxDate || ms < -maxDate {
		return "Invalid Date"
	}
	return time.UnixMilli(ms).UTC().Format("Mon, 02 Jan 2006 15:04:05 GMT")
}

// queryParam is the first value of name in a query, as URLSearchParams.get reads it, and whether the query has one.
func queryParam(query, name string) (string, bool) {
	for pair := range strings.SplitSeq(query, "&") {
		k, v, _ := strings.Cut(pair, "=")
		if decodeForm(k) == name {
			return decodeForm(v), true
		}
	}
	return "", false
}

// decodeForm decodes a part of a query as URLSearchParams does: + is a space, %XX a byte (a % without two hex digits
// stays as it is), and bytes that are not UTF-8 become U+FFFD.
func decodeForm(s string) string {
	s = strings.ReplaceAll(s, "+", " ")
	var b []byte
	for i := 0; i < len(s); i++ {
		if s[i] == '%' && i+2 < len(s) && isHex(s[i+1]) && isHex(s[i+2]) {
			b = append(b, unhex(s[i+1])<<4|unhex(s[i+2]))
			i += 2
			continue
		}
		b = append(b, s[i])
	}
	return strings.ToValidUTF8(string(b), string(utf8.RuneError))
}

func isHex(c byte) bool { return c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F' }

func unhex(c byte) byte {
	switch {
	case c >= 'a':
		return c - 'a' + 10
	case c >= 'A':
		return c - 'A' + 10
	}
	return c - '0'
}

// encodeURIComponent is JavaScript's: all but A-Z a-z 0-9 - _ . ! ~ * ' ( ) is escaped, as the bytes of its UTF-8.
func encodeURIComponent(s string) string {
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte("-_.!~*'()", c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}
