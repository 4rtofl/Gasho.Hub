// Package files serves the files of the screen (GASHO_WEB_DIST) over plain net/http, in front of the Laravel Go
// application, as server.ts of the TypeScript gasho-hub (4rtofl/Gasho 3cbef57) and src/web.rs of the Rust gasho-hub
// serve them: any path but /api/ and the WebSocket relay; a path the screen routes itself gets index.html. The
// installed plugins' files (/plugins/) go to registered browsers only. A request
// with Range gets the part it asks for (http.ServeContent). This package does not depend on Laravel Go.
package files

import (
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// Files serves the screen.
type Files struct {
	// WebDist is the built screen.
	WebDist string
	// Registered says whether a request comes from a registered browser (its cookie): the installed plugins' files are
	// for those only. Nil: none is.
	Registered func(r *http.Request) (bool, error)
	// PluginFile is a file of a version of a plugin (id, hash, the file relative to its folder), to serve: false when
	// there is no such file. Nil: none is.
	PluginFile func(id, hash, rel string) (string, bool)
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
	decoded, ok := DecodeURIComponent(pathname)
	if !ok {
		Text(w, http.StatusBadRequest, "bad request")
		return
	}
	rel := strings.TrimLeft(decoded, "/")
	root := filepath.Clean(f.WebDist)
	file := filepath.Join(root, rel)
	if file != root && !strings.HasPrefix(file, root+string(filepath.Separator)) {
		w.WriteHeader(http.StatusForbidden)
		return
	}
	if info, err := os.Stat(file); rel == "" || err != nil || info.IsDir() {
		file = filepath.Join(root, "index.html")
	}
	if _, err := os.Stat(file); err != nil {
		Text(w, http.StatusServiceUnavailable, "gasho-web is not built yet (npm run web:build)")
		return
	}
	// Vite puts a hash in the name of each file it writes to assets/; the others keep their names, so the browser
	// asks whether they changed. The Service Worker (Web Push) is never kept, so an update of the screen reaches it.
	served, _ := filepath.Rel(root, file)
	cache := "no-cache"
	switch {
	case served == "sw.js":
		cache = "no-store"
	case served == "assets" || strings.HasPrefix(served, "assets"+string(filepath.Separator)):
		cache = "public, max-age=31536000, immutable"
	}
	SendFile(w, r, file, map[string]string{"Content-Type": MimeOf(file), "Cache-Control": cache})
}

// servePlugin serves a plugin's file, to registered browsers: /plugins/<id>/<hash>/<file>. The hash is the version,
// so a file never changes under its URL.
func (f *Files) servePlugin(w http.ResponseWriter, r *http.Request, pathname string) {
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
	SendFile(w, r, file, map[string]string{
		"Content-Type":           MimeOf(file),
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
