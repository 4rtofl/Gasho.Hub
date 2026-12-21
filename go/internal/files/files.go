// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package files serves what gasho-hub serves over plain net/http, in front of the Laravel Go application, beside /api/
// and the WebSocket relay: the installed plugins' files (/plugins/), to registered browsers only, with the part a Range
// asks for (http.ServeContent), gzipped to a browser that accepts it where they are text (web.js, web.css). It served
// the screen too, as server.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and src/web.rs of the Rust one
// did, until gasho-web took it over (4rtofl/Gasho.Epic#4): a browser that opens gasho-hub now is shown where gasho-web
// is. This package does not depend on Laravel Go.
package files

import (
	"bytes"
	"compress/gzip"
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// Files serves the plugins' files, and shows the way to gasho-web.
type Files struct {
	// WebPort is gasho-web's port, on the host name the browser opened gasho-hub with.
	WebPort int
	// Registered says whether a request comes from a registered browser (its cookie): the installed plugins' files are
	// for those only. Nil: none is.
	Registered func(r *http.Request) (bool, error)
	// PluginFile is a file of a version of a plugin (id, hash, the file relative to its folder), to serve: false when
	// there is no such file. Nil: none is.
	PluginFile func(id, hash, rel string) (string, bool)
	// Machine says whether a request comes from a registered gasho-daemon (Authorization: Bearer <machine id>.<token>):
	// the components of plugins are for those too. Nil: none is.
	Machine func(r *http.Request) (bool, error)
	// PluginComponent is a component of a plugin (plugin API 2) by its SHA-256, to serve: false when the plugin has no
	// such component. Nil: none is.
	PluginComponent func(id, sha256 string) (string, bool)

	// mu guards gzipped and gzippedBytes.
	mu sync.Mutex
	// gzipped holds the plugins' text files gzipped (by the file's path), so that each is compressed once: a file never
	// changes under its URL (the hash is the version).
	gzipped map[string]*gzipped
	// gzippedBytes is how much gzipped holds.
	gzippedBytes int
}

// gzipped is a file of a size and time, gzipped: nil where gzip does not make it smaller.
type gzipped struct {
	size    int64
	mod     time.Time
	once    sync.Once
	body    []byte
	err     error
	counted bool
}

const (
	// gzipLargest is the largest file gzipped (read whole into memory for it); a larger one is sent as it is.
	gzipLargest = 8 << 20
	// gzipKept is how much of the gzipped files is kept: past it, the others (as of plugins' versions removed) are let
	// go of, and gzipped again when asked for.
	gzipKept = 32 << 20
)

// ServeHTTP serves the file of the request's path.
func (f *Files) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	pathname := r.URL.EscapedPath()
	if strings.HasPrefix(pathname, "/plugins/") {
		f.servePlugin(w, r, pathname)
		return
	}
	// The media of sessions are for registered browsers only; they are moved from the Rust gasho-hub (src/media.rs) in
	// the next step of Gasho.Hub#13.
	if strings.HasPrefix(pathname, "/media/") {
		Text(w, http.StatusNotFound, "not found")
		return
	}
	f.moved(w, r)
}

// moved is what a browser that opens gasho-hub is shown: a page with a link to gasho-web, on the host name it opened
// gasho-hub with. Not a redirect: while gasho-web is stopped, a browser would go back and forth. A path of a file
// (with an extension: the screen's assets, asked for by a page of before) is 404.
func (f *Files) moved(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		Text(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	if strings.Contains(path.Base(r.URL.Path), ".") {
		Text(w, http.StatusNotFound, "not found")
		return
	}
	host := r.Host
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	scheme := "http"
	if r.TLS != nil {
		scheme = "https"
	}
	link := (&url.URL{Scheme: scheme, Host: net.JoinHostPort(strings.Trim(host, "[]"), strconv.Itoa(f.WebPort)), Path: "/"}).String()
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(http.StatusOK)
	if r.Method == http.MethodHead {
		return
	}
	_, _ = io.WriteString(w, MovedPage(link))
}

// MovedPage is the page that shows the way to gasho-web at link.
func MovedPage(link string) string {
	l := html.EscapeString(link)
	return `<!doctype html>
<html lang="ja">
<meta charset="utf-8">
<meta name="viewport" content="width=device-width, initial-scale=1">
<title>Gasho</title>
<body style="font-family: system-ui, sans-serif; max-width: 36rem; margin: 3rem auto; padding: 0 1rem; line-height: 1.7">
<h1 style="font-size: 1.3rem">Gasho の画面は gasho-web に移りました</h1>
<p>ここは Gasho サーバー（gasho-hub）です。画面は gasho-web が配っています。</p>
<p><a href="` + l + `">` + l + `</a></p>
<p style="color: #666; font-size: .9rem">開けないときは、Gasho サーバーのマシンで gasho-web が動いているかを確かめてください。</p>
</body>
</html>
`
}

// componentsPath is the part of the path of a plugin's component after its id: /plugins/<id>/components/<sha256>.
const componentsPath = "components"

// servePlugin serves a plugin's file, to registered browsers: /plugins/<id>/<hash>/<file>. The hash is the version,
// so a file never changes under its URL. A plugin's component (/plugins/<id>/components/<sha256>) goes to registered
// gasho-daemons too (serveComponent).
func (f *Files) servePlugin(w http.ResponseWriter, r *http.Request, pathname string) {
	if parts := strings.Split(strings.TrimPrefix(pathname, "/plugins/"), "/"); len(parts) >= 2 && parts[1] == componentsPath {
		f.serveComponent(w, r, parts)
		return
	}
	registered := false
	if f.Registered != nil {
		ok, err := f.Registered(r)
		if err != nil {
			hublog.Logf("cannot check the cookie: %v", err)
			Text(w, http.StatusInternalServerError, "internal error")
			return
		}
		registered = ok
	}
	if !registered {
		Text(w, http.StatusUnauthorized, "this browser is not registered")
		return
	}
	var parts []string
	for _, p := range strings.Split(strings.TrimPrefix(pathname, "/plugins/"), "/") {
		decoded, ok := DecodeURIComponent(p)
		if !ok {
			Text(w, http.StatusNotFound, "not found")
			return
		}
		parts = append(parts, decoded)
	}
	id, hash, rest := parts[0], "", ""
	if len(parts) > 1 {
		hash = parts[1]
	}
	if len(parts) > 2 {
		rest = strings.Join(parts[2:], "/")
	}
	file, ok := "", false
	if f.PluginFile != nil {
		file, ok = f.PluginFile(id, hash, rest)
	}
	if !ok {
		Text(w, http.StatusNotFound, "not found")
		return
	}
	headers := map[string]string{
		"Content-Type":           MimeOf(file),
		"Cache-Control":          "private, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
	}
	if !Compressible(headers["Content-Type"]) {
		SendFile(w, r, file, headers)
		return
	}
	// Added, beside the Vary: Origin of the CORS headers (origins.Policy.Files).
	w.Header().Add("Vary", "Accept-Encoding")
	// A Range asks for a part of the file itself, as before.
	if r.Header.Get("Range") != "" || accepted(r.Header.Values("Accept-Encoding"), "gzip") <= 0 {
		SendFile(w, r, file, headers)
		return
	}
	f.sendGzipped(w, r, file, headers)
}

// serveComponent serves a plugin's component (plugin API 2, 4rtofl/Gasho.Hub#334) by its SHA-256, to registered
// gasho-daemons (their token) and registered browsers and apps (their cookie): parts is the path after /plugins/ (id,
// "components", sha256). Never gzipped: it is checked by its SHA-256 as it is. Its name never changes what it holds,
// so it is kept as long as a browser likes.
func (f *Files) serveComponent(w http.ResponseWriter, r *http.Request, parts []string) {
	allowed := false
	for _, check := range []func(*http.Request) (bool, error){f.Machine, f.Registered} {
		if check == nil || allowed {
			continue
		}
		ok, err := check(r)
		if err != nil {
			hublog.Logf("cannot check the credentials: %v", err)
			Text(w, http.StatusInternalServerError, "internal error")
			return
		}
		allowed = ok
	}
	if !allowed {
		Text(w, http.StatusUnauthorized, "not registered")
		return
	}
	id, ok := DecodeURIComponent(parts[0])
	if !ok || len(parts) != 3 || f.PluginComponent == nil {
		Text(w, http.StatusNotFound, "not found")
		return
	}
	file, ok := f.PluginComponent(id, parts[2])
	if !ok {
		Text(w, http.StatusNotFound, "not found")
		return
	}
	SendFile(w, r, file, map[string]string{
		"Content-Type":           "application/wasm",
		"Cache-Control":          "private, max-age=31536000, immutable",
		"X-Content-Type-Options": "nosniff",
	})
}

// Compressible says whether a file of a Content-Type is text, which gzip makes smaller: text, JavaScript, JSON, SVG.
// The others (images, sound, fonts) are compressed in their own formats already.
func Compressible(contentType string) bool {
	switch contentType {
	case "application/json", "application/manifest+json", "image/svg+xml":
		return true
	}
	return strings.HasPrefix(contentType, "text/")
}

// accepted is the weight (q) that Accept-Encoding gives coding: 0 where it does not accept it, as when there is no
// Accept-Encoding. "*" gives its weight to the codings it does not name. As gasho-web's (4rtofl/Gasho.Web
// go/internal/files).
func accepted(values []string, coding string) float64 {
	named, others := -1.0, -1.0
	for _, value := range values {
		for _, part := range strings.Split(value, ",") {
			name, params, _ := strings.Cut(part, ";")
			q := 1.0
			for _, param := range strings.Split(params, ";") {
				if k, v, ok := strings.Cut(param, "="); ok && strings.EqualFold(strings.TrimSpace(k), "q") {
					var err error
					if q, err = strconv.ParseFloat(strings.TrimSpace(v), 64); err != nil {
						q = 0
					}
				}
			}
			switch strings.ToLower(strings.TrimSpace(name)) {
			case coding:
				named = q
			case "*":
				others = q
			}
		}
	}
	if named >= 0 {
		return named
	}
	return max(others, 0)
}

// sendGzipped sends a file gzipped, with headers and Content-Encoding: gzip; as it is (SendFile) where gzip does not
// make it smaller, or it is too large to be gzipped in memory. One that cannot be read is answered with 500.
func (f *Files) sendGzipped(w http.ResponseWriter, r *http.Request, file string, headers map[string]string) {
	opened, err := os.Open(file)
	if err != nil {
		hublog.Logf("cannot read %s: %v", file, err)
		Text(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer opened.Close()
	body, err := f.gzipFile(file, opened)
	if err == nil && body == nil {
		// The file is read from its start again, if it was read to gzip it.
		_, err = opened.Seek(0, io.SeekStart)
	}
	if err != nil {
		hublog.Logf("cannot read %s: %v", file, err)
		Text(w, http.StatusInternalServerError, "internal error")
		return
	}
	if body == nil {
		send(w, r, opened, headers)
		return
	}
	for k, v := range headers {
		w.Header().Set(k, v)
	}
	w.Header().Set("Content-Encoding", "gzip")
	w.Header().Set("Content-Length", strconv.Itoa(len(body)))
	w.WriteHeader(http.StatusOK)
	if r.Method != http.MethodHead {
		_, _ = w.Write(body)
	}
}

// gzipFile is the opened file gzipped, compressed the first time it is asked for and kept: nil where gzip does not make it
// smaller, or it is larger than gzipLargest. A file whose size or time changed is gzipped again.
func (f *Files) gzipFile(file string, opened *os.File) ([]byte, error) {
	info, err := opened.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() > gzipLargest {
		return nil, nil
	}
	f.mu.Lock()
	if f.gzipped == nil {
		f.gzipped = map[string]*gzipped{}
	}
	g := f.gzipped[file]
	if g == nil || g.size != info.Size() || !g.mod.Equal(info.ModTime()) {
		if g != nil && g.counted {
			f.gzippedBytes -= len(g.body)
		}
		g = &gzipped{size: info.Size(), mod: info.ModTime()}
		f.gzipped[file] = g
	}
	f.mu.Unlock()
	g.once.Do(func() { g.body, g.err = gzipOf(opened, info.Size()) })
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.gzipped[file] == g {
		switch {
		case g.err != nil:
			// Read again when asked for again.
			delete(f.gzipped, file)
		case !g.counted:
			g.counted = true
			f.gzippedBytes += len(g.body)
			if f.gzippedBytes > gzipKept {
				f.gzipped = map[string]*gzipped{file: g}
				f.gzippedBytes = len(g.body)
			}
		}
	}
	return g.body, g.err
}

// gzipOf is what src holds (size bytes), gzipped: nil where that is not smaller.
func gzipOf(src io.Reader, size int64) ([]byte, error) {
	var b bytes.Buffer
	z := gzip.NewWriter(&b)
	if _, err := io.Copy(z, src); err != nil {
		return nil, err
	}
	if err := z.Close(); err != nil {
		return nil, err
	}
	if int64(b.Len()) >= size {
		return nil, nil
	}
	return b.Bytes(), nil
}

// SendFile sends a file with headers, the part a Range asks for if it asks for one. One that cannot be opened (removed
// since it was found, as by an update) is answered with 500.
func SendFile(w http.ResponseWriter, r *http.Request, file string, headers map[string]string) {
	opened, err := os.Open(file)
	if err != nil {
		hublog.Logf("cannot read %s: %v", file, err)
		Text(w, http.StatusInternalServerError, "internal error")
		return
	}
	defer opened.Close()
	send(w, r, opened, headers)
}

// send sends an opened file with headers, the part a Range asks for if it asks for one.
func send(w http.ResponseWriter, r *http.Request, opened *os.File, headers map[string]string) {
	for k, v := range headers {
		w.Header().Set(k, v)
	}
	// No Last-Modified, and Accept-Ranges only in answer to a Range: what the TypeScript gasho-hub answers to a
	// request without one stays as it was.
	if r.Header.Get("Range") == "" {
		w = &noAcceptRanges{ResponseWriter: w}
	}
	http.ServeContent(w, r, "", time.Time{}, opened)
}

// noAcceptRanges takes away the Accept-Ranges that http.ServeContent adds.
type noAcceptRanges struct {
	http.ResponseWriter
	wrote bool
}

func (w *noAcceptRanges) WriteHeader(status int) {
	if !w.wrote {
		w.wrote = true
		w.Header().Del("Accept-Ranges")
	}
	w.ResponseWriter.WriteHeader(status)
}

func (w *noAcceptRanges) Write(b []byte) (int, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return w.ResponseWriter.Write(b)
}

func (w *noAcceptRanges) ReadFrom(src io.Reader) (int64, error) {
	if !w.wrote {
		w.WriteHeader(http.StatusOK)
	}
	return io.Copy(w.ResponseWriter, src)
}

func (w *noAcceptRanges) Unwrap() http.ResponseWriter { return w.ResponseWriter }

// Text answers with a line of text.
func Text(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "text/plain; charset=utf-8")
	w.WriteHeader(status)
	_, _ = io.WriteString(w, body)
}

// Mime is the Content-Type of a file's extension, as the TypeScript gasho-hub gives it.
func Mime(ext string) string {
	switch ext {
	case "html":
		return "text/html; charset=utf-8"
	case "js", "mjs":
		return "text/javascript; charset=utf-8"
	case "css":
		return "text/css; charset=utf-8"
	case "json", "map":
		return "application/json"
	case "svg":
		return "image/svg+xml"
	case "png":
		return "image/png"
	case "ico":
		return "image/x-icon"
	case "webmanifest":
		return "application/manifest+json"
	case "woff2":
		return "font/woff2"
	case "txt":
		return "text/plain; charset=utf-8"
	case "jpg":
		return "image/jpeg"
	case "webp":
		return "image/webp"
	case "mp3":
		return "audio/mpeg"
	}
	return "application/octet-stream"
}

// MimeOf is the Content-Type of a file.
func MimeOf(file string) string {
	return Mime(strings.TrimPrefix(filepath.Ext(file), "."))
}

// DecodeURIComponent decodes %XX as JavaScript's decodeURIComponent does; false where it would throw (a % not followed
// by two hex digits, or bytes that are not UTF-8).
func DecodeURIComponent(s string) (string, bool) { return auth.DecodeURIComponent(s) }
