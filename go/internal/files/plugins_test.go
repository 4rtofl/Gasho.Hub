// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package files

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
)

// plugins.test.ts:119 (4rtofl/Gasho.Legacy 3cbef57): a plugin's files, to registered browsers only, and nothing outside
// the plugin's version.
func TestAPluginsFilesGoToRegisteredBrowsersOnly(t *testing.T) {
	const component = "\x00asm\x0d\x00\x01\x00"
	sha := strings.Repeat("0123456789abcdef", 4)
	file := filepath.Join(t.TempDir(), "app.wasm")
	if err := os.WriteFile(file, []byte(component), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	var failure error
	f := &Files{
		Registered: func(r *http.Request) (bool, error) { return r.Header.Get("Cookie") == "ok", failure },
		PluginComponent: func(id, sha256 string) (string, bool) {
			asked = append(asked, id+"|"+sha256)
			return file, id == "hello" && sha256 == sha
		},
	}
	get := func(path, cookie string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		if cookie != "" {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	path := "/plugins/hello/components/" + sha
	w := get(path, "ok")
	if w.Code != 200 || w.Body.String() != component || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Type") != "application/wasm" {
		t.Errorf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	// Outside its folder, a path that cannot be decoded, and one that names no component.
	for _, path := range []string{
		"/plugins/..%2Fhello/components/" + sha, "/plugins/hello/components/..%2F..%2Fhello%2Fapp.wasm", "/plugins/%E0%A4/components/" + sha,
		"/plugins/hello/components/" + sha + "/x", "/plugins/hello/components", "/plugins/hello",
	} {
		if w := get(path, "ok"); w.Code != 404 || w.Body.String() != "not found" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	want := []string{"hello|" + sha, "../hello|" + sha, "hello|..%2F..%2Fhello%2Fapp.wasm"}
	if !slices.Equal(asked, want) {
		t.Errorf("asked for %q", asked)
	}
	if w := get(path, ""); w.Code != 401 || w.Body.String() != "not registered" {
		t.Errorf("no cookie: %d %s", w.Code, w.Body)
	}
	// Where a screen from before reads a web.js: there is none for anyone, which only a registered browser is told.
	before := "/plugins/hello/0123456789abcdef/web.js"
	if w := get(before, "ok"); w.Code != 404 || w.Body.String() != "not found" {
		t.Errorf("web.js: %d %s", w.Code, w.Body)
	}
	if w := get(before, ""); w.Code != 401 || w.Body.String() != "this browser is not registered" {
		t.Errorf("web.js, no cookie: %d %s", w.Code, w.Body)
	}
	failure = errors.New("db")
	for _, path := range []string{path, before} {
		if w := get(path, "ok"); w.Code != 500 || w.Body.String() != "internal error" {
			t.Errorf("a failure: %s: %d %s", path, w.Code, w.Body)
		}
	}
	if len(asked) != len(want) {
		t.Errorf("asked for one it does not answer: %q", asked)
	}
}

// A plugin's file is sent in parts for a Range (its media, say), as the screen's files were.
func TestAPluginsFileIsSentInPartsForARange(t *testing.T) {
	file := filepath.Join(t.TempDir(), "app.wasm")
	if err := os.WriteFile(file, []byte("0123456789"), 0o644); err != nil {
		t.Fatal(err)
	}
	f := &Files{
		Registered:      func(*http.Request) (bool, error) { return true, nil },
		PluginComponent: func(string, string) (string, bool) { return file, true },
	}
	ask := func(method, rng string) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "/plugins/p/components/"+strings.Repeat("0", 64), nil)
		if rng != "" {
			r.Header.Set("Range", rng)
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	if w := ask("GET", "bytes=2-5"); w.Code != 206 || w.Body.String() != "2345" || w.Header().Get("Content-Range") != "bytes 2-5/10" ||
		w.Header().Get("Accept-Ranges") != "bytes" || w.Header().Get("Content-Type") != "application/wasm" {
		t.Fatalf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	if w := ask("GET", "bytes=-3"); w.Code != 206 || w.Body.String() != "789" {
		t.Fatalf("the last bytes: %d %s", w.Code, w.Body)
	}
	if w := ask("GET", "bytes=20-"); w.Code != 416 || w.Header().Get("Content-Range") != "bytes */10" {
		t.Fatalf("out of the file: %d %v", w.Code, w.Header())
	}
	if w := ask("HEAD", ""); w.Code != 200 || w.Header().Get("Content-Length") != "10" || w.Body.Len() != 0 {
		t.Fatalf("HEAD: %d %v", w.Code, w.Header())
	}
}

// A plugin's component (4rtofl/Gasho.Hub#334) goes, by its SHA-256, to gasho-daemons (their token) and to registered
// browsers and apps (their cookie): never without either, nor by a SHA-256 the plugin does not have.
func TestAPluginsComponentGoesByItsSHA256ToGashoDaemonsAndRegisteredBrowsersOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "daemon.wasm")
	body := "\x00asm\x01\x00\x00\x00 the daemon part"
	if err := os.WriteFile(file, []byte(body), 0o644); err != nil {
		t.Fatal(err)
	}
	const sha = "edb563c9cf2bd777ed33936c84f69faebf9dd766e96a26089b3df672bd35173e"
	var failure error
	f := &Files{
		Registered: func(r *http.Request) (bool, error) { return r.Header.Get("Cookie") == "ok", failure },
		Machine:    func(r *http.Request) (bool, error) { return r.Header.Get("Authorization") == "Bearer m.token", failure },
		PluginComponent: func(id, sha256 string) (string, bool) {
			return file, id == "hello" && sha256 == sha
		},
	}
	get := func(path string, headers ...string) *httptest.ResponseRecorder {
		r := httptest.NewRequest("GET", path, nil)
		for i := 0; i+1 < len(headers); i += 2 {
			r.Header.Set(headers[i], headers[i+1])
		}
		w := httptest.NewRecorder()
		f.ServeHTTP(w, r)
		return w
	}
	path := "/plugins/hello/components/" + sha
	for name, w := range map[string]*httptest.ResponseRecorder{
		"a gasho-daemon": get(path, "Authorization", "Bearer m.token"),
		"a browser":      get(path, "Cookie", "ok"),
	} {
		if w.Code != 200 || w.Body.String() != body || w.Header().Get("Content-Type") != "application/wasm" ||
			w.Header().Get("Content-Length") != strconv.Itoa(len(body)) ||
			w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" || w.Header().Get("X-Content-Type-Options") != "nosniff" ||
			w.Header().Get("Content-Encoding") != "" {
			t.Errorf("%s: %d %v %q", name, w.Code, w.Header(), w.Body)
		}
	}
	// Gzipped for none: it is checked by its SHA-256 as it is.
	if w := get(path, "Cookie", "ok", "Accept-Encoding", "gzip"); w.Header().Get("Content-Encoding") != "" || w.Body.String() != body {
		t.Errorf("gzip: %v", w.Header())
	}
	for name, w := range map[string]*httptest.ResponseRecorder{
		"no one":         get(path),
		"a wrong token":  get(path, "Authorization", "Bearer m.wrong"),
		"a wrong cookie": get(path, "Cookie", "no"),
	} {
		if w.Code != 401 || w.Body.String() != "not registered" {
			t.Errorf("%s: %d %s", name, w.Code, w.Body)
		}
	}
	for _, p := range []string{
		"/plugins/other/components/" + sha,
		"/plugins/hello/components/" + strings.Repeat("0", 64),
		"/plugins/hello/components/" + sha + "/x",
		"/plugins/hello/components/",
	} {
		if w := get(p, "Authorization", "Bearer m.token"); w.Code != 404 || w.Body.String() != "not found" {
			t.Errorf("%s: %d %s", p, w.Code, w.Body)
		}
	}
	// A gasho-daemon's token is for the components only, not for where the files of the web parts were.
	if w := get("/plugins/hello/0123456789abcdef/web.js", "Authorization", "Bearer m.token"); w.Code != 401 {
		t.Errorf("a web part's file: %d", w.Code)
	}
	failure = errors.New("db")
	if w := get(path, "Authorization", "Bearer m.token"); w.Code != 500 || w.Body.String() != "internal error" {
		t.Errorf("a failure: %d %s", w.Code, w.Body)
	}
}
