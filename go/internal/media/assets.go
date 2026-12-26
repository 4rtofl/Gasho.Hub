// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package media

import (
	"context"
	"net/http"
	"slices"
	"strconv"
	"strings"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

// ReadAsset reads length bytes from offset of an image a plugin shows from a working server (relay.Hub.PluginAsset).
type ReadAsset func(machine, plugin, name string, offset, length int64) relay.MediaAnswer

// Assets serves /plugin-assets/ to registered browsers and hands any other path to Next: the images the plugins show from
// a working server (`gasho-asset:` in a view's tree, plugin API 2.2, 4rtofl/Gasho.Hub#403), GET
// /plugin-assets/<machine>/<plugin>/<the image's SHA-256>.
type Assets struct {
	// Ctx reaches hub.db, as Media's.
	Ctx  context.Context
	Read ReadAsset
	Next http.Handler
}

// assetTypes are the images served.
var assetTypes = []string{"image/png", "image/jpeg", "image/gif", "image/webp"}

// ServeHTTP answers /plugin-assets/… for a registered browser.
func (a *Assets) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	pathname := r.URL.EscapedPath()
	if !strings.HasPrefix(pathname, "/plugin-assets/") {
		a.Next.ServeHTTP(w, r)
		return
	}
	if registered(a.Ctx, w, r) {
		a.serve(w, r, pathname)
	}
}

// serve answers GET (and HEAD) with the image, read from the working server part by part: only one of assetTypes, as both
// the gasho-daemon and its first bytes say. The browser keeps it: other bytes have another name.
func (a *Assets) serve(w http.ResponseWriter, r *http.Request, pathname string) {
	head := r.Method == http.MethodHead
	if r.Method != http.MethodGet && !head {
		w.Header().Set("Allow", "GET, HEAD")
		files.Text(w, http.StatusMethodNotAllowed, "method not allowed")
		return
	}
	segments := strings.Split(strings.TrimPrefix(pathname, "/plugin-assets/"), "/")
	if len(segments) != 3 || !relay.IsAssetName(segments[2]) {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	machine, ok1 := auth.DecodeURIComponent(segments[0])
	plugin, ok2 := auth.DecodeURIComponent(segments[1])
	if !ok1 || !ok2 || machine == "" || plugin == "" {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	read := func(offset, length int64) relay.MediaAnswer {
		return a.Read(machine, plugin, segments[2], offset, length)
	}
	first := read(0, relay.MaxMediaPart)
	if first.Failed() {
		fail(w, first.Status, first.Error)
		return
	}
	if !slices.Contains(assetTypes, first.Mime) || http.DetectContentType(first.Bytes) != first.Mime {
		fail(w, http.StatusNotFound, "not found")
		return
	}
	got := int64(len(first.Bytes))
	if got != min(first.Size, relay.MaxMediaPart) {
		fail(w, http.StatusBadGateway, "working server の答えが正しくありません。")
		return
	}
	h := w.Header()
	h.Set("Content-Type", first.Mime)
	h.Set("Content-Length", strconv.FormatInt(first.Size, 10))
	h.Set("Cache-Control", "private, max-age=31536000, immutable")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Content-Security-Policy", "default-src 'none'; sandbox")
	if head {
		return
	}
	if _, err := w.Write(first.Bytes); err != nil || got == first.Size {
		return
	}
	// Its time may change meanwhile (the gasho-daemon keeps those used last); its bytes do not.
	send(w, got, first.Size-1, read, func(p relay.MediaAnswer) bool { return p.Size == first.Size })
}
