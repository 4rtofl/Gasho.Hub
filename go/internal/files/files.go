// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package files serves what gasho-hub serves over plain net/http, in front of the Laravel Go application, beside /api/
// and the WebSocket relay: the components of the installed plugins (/plugins/<id>/components/<sha256>), to registered
// browsers and gasho-daemons only, with the part a Range asks for (http.ServeContent). It served the files of their web
// parts (web.js) too, until they were taken away (4rtofl/Gasho.Hub#408), and the screen, as server.ts of the TypeScript
// gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and src/web.rs of the Rust one did, until gasho-web took it over
// (4rtofl/Gasho.Epic#4): a browser that opens gasho-hub now is shown where gasho-web is. This package does not depend on
// Laravel Go.
package files

import (
	"html"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path"
	"strconv"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// Files serves the plugins' components, and shows the way to gasho-web.
type Files struct {
	// WebPort is gasho-web's port, on the host name the browser opened gasho-hub with.
	WebPort int
	// Registered says whether a request comes from a registered browser (its cookie): what is under
	// /plugins/ is for those, and the components for registered gasho-daemons too. Nil: none is.
	Registered func(r *http.Request) (bool, error)
	// Machine says whether a request comes from a registered gasho-daemon (Authorization: Bearer <machine id>.<token>):
	// the components of plugins are for those too. Nil: none is.
	Machine func(r *http.Request) (bool, error)
	// PluginComponent is a component of a plugin (plugin API 2) by its SHA-256, to serve: false when the plugin has no
	// such component. Nil: none is.
	PluginComponent func(id, sha256 string) (string, bool)
}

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

// servePlugin serves a plugin's component (/plugins/<id>/components/<sha256>, serveComponent). Nothing else is there: a
// screen from before that reads the files of a web part (/plugins/<id>/<hash>/web.js) is told so, when it is registered
// (docs/compatibility.md).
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
	Text(w, http.StatusNotFound, "not found")
}

// serveComponent serves a plugin's component (plugin API 2, 4rtofl/Gasho.Hub#334) by its SHA-256, to registered
// gasho-daemons (their token) and registered browsers and apps (their cookie): parts is the path after /plugins/ (id,
// "components", sha256). Not gzipped: it is checked by its SHA-256 as it is. Its name never changes what it holds,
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

// DecodeURIComponent decodes %XX as JavaScript's decodeURIComponent does; false where it would throw (a % not followed
// by two hex digits, or bytes that are not UTF-8).
func DecodeURIComponent(s string) (string, bool) { return auth.DecodeURIComponent(s) }
