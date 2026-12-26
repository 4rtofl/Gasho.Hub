// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package media

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

var (
	png  = []byte("\x89PNG\r\n\x1a\n the rest")
	jpeg = []byte("\xff\xd8\xff\xe0 the rest")
	gif  = []byte("GIF89a the rest")
	webp = []byte("RIFF\x10\x00\x00\x00WEBPVP8 the rest")
)

const asset = "00112233445566778899aabbccddeeff00112233445566778899aabbccddeeff"

// fakeAsset is the image asset of hello on m, read as plugin.asset.get reads it; it says the file is touched each time.
func fakeAsset(mime string, data []byte) ReadAsset {
	var mtime int64
	return func(machine, plugin, name string, offset, length int64) relay.MediaAnswer {
		if machine != "m" || plugin != "hello" || name != asset {
			return relay.MediaAnswer{Status: http.StatusNotFound, Error: "ありません。"}
		}
		mtime++
		size := int64(len(data))
		return relay.MediaAnswer{Mime: mime, Size: size, Mtime: mtime, Offset: offset,
			Bytes: data[min(offset, size):min(offset+length, size)]}
	}
}

func getAsset(read ReadAsset, method, path string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, path, nil)
	w := httptest.NewRecorder()
	(&Assets{Read: read}).serve(w, r, r.URL.EscapedPath())
	return w
}

// 2. An image is answered whole, across parts, to be kept by the browser for good: its name is of its bytes.
func TestAPluginsImageIsAnsweredToBeKeptForGood(t *testing.T) {
	big := append(bytes.Clone(png), bytes.Repeat([]byte("0123456789abcdef"), relay.MaxMediaPart/16*2+3)...)
	for _, c := range []struct {
		mime string
		data []byte
	}{{"image/png", png}, {"image/jpeg", jpeg}, {"image/gif", gif}, {"image/webp", webp}, {"image/png", big}} {
		for _, method := range []string{http.MethodGet, http.MethodHead} {
			w := getAsset(fakeAsset(c.mime, c.data), method, "/plugin-assets/m/hello/"+asset)
			h := w.Header()
			if w.Code != http.StatusOK || h.Get("Content-Type") != c.mime || h.Get("Cache-Control") != "private, max-age=31536000, immutable" ||
				h.Get("X-Content-Type-Options") != "nosniff" || h.Get("Content-Security-Policy") != "default-src 'none'; sandbox" {
				t.Errorf("%s %s: %d %v", method, c.mime, w.Code, h)
			}
			if want := c.data; method == http.MethodGet && !bytes.Equal(w.Body.Bytes(), want) || method == http.MethodHead && w.Body.Len() != 0 {
				t.Errorf("%s %s: %d bytes of %d", method, c.mime, w.Body.Len(), len(want))
			}
		}
	}
	if w := getAsset(fakeAsset("image/png", png), http.MethodPost, "/plugin-assets/m/hello/"+asset); w.Code != http.StatusMethodNotAllowed {
		t.Errorf("POST: %d", w.Code)
	}
}

// 3. What is not a name, no image of the plugin's, and what is not one of the four kinds of image by its bytes too are
// not found, and are not kept by the browser.
func TestWhatIsNotAPluginsImageIsNotFound(t *testing.T) {
	for _, path := range []string{
		"/plugin-assets/", "/plugin-assets/m/hello", "/plugin-assets/m/hello/" + asset + "/x", "/plugin-assets/m/hello/%zz",
		"/plugin-assets//hello/" + asset, "/plugin-assets/m//" + asset,
		"/plugin-assets/m/hello/" + strings.ToUpper(asset), "/plugin-assets/m/hello/" + asset[1:], "/plugin-assets/m/hello/..%2Fsecret",
		"/plugin-assets/m/other/" + asset, "/plugin-assets/n/hello/" + asset, "/plugin-assets/m/hello/" + strings.Repeat("0", 64),
	} {
		r := httptest.NewRequest(http.MethodGet, "/", nil)
		w := httptest.NewRecorder()
		(&Assets{Read: fakeAsset("image/png", png)}).serve(w, r, path)
		if w.Code != http.StatusNotFound || w.Header().Get("Cache-Control") != "no-store" {
			t.Errorf("%s: %d %v", path, w.Code, w.Header())
		}
	}
	for _, c := range []struct {
		mime string
		data []byte
	}{
		{"image/svg+xml", []byte("<svg xmlns='http://www.w3.org/2000/svg'/>")},
		{"text/html", []byte("<script>alert(1)</script>")},
		{"image/png", []byte("<script>alert(1)</script>")},
		{"image/png", jpeg},
		{"text/html", png},
		{"image/bmp", []byte("BM the rest")},
		{"image/png", nil},
	} {
		if w := getAsset(fakeAsset(c.mime, c.data), http.MethodGet, "/plugin-assets/m/hello/"+asset); w.Code != http.StatusNotFound || w.Header().Get("Content-Type") == "image/png" {
			t.Errorf("%s %q: %d %v", c.mime, c.data, w.Code, w.Header())
		}
	}
	// Why the working server could not be asked.
	offline := func(string, string, string, int64, int64) relay.MediaAnswer {
		return relay.MediaAnswer{Status: 503, Error: "この working server はオフラインです。"}
	}
	if w := getAsset(offline, http.MethodGet, "/plugin-assets/m/hello/"+asset); w.Code != 503 || w.Header().Get("Cache-Control") != "no-store" {
		t.Errorf("offline: %d %v", w.Code, w.Header())
	}
}
