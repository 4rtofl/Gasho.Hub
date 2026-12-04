package files

import (
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"testing"
)

// plugins.test.ts:119 (4rtofl/Gasho 3cbef57): a plugin's files, to registered browsers only, and nothing outside the
// plugin's version.
func TestAPluginsFilesGoToRegisteredBrowsersOnly(t *testing.T) {
	file := filepath.Join(t.TempDir(), "web.js")
	if err := os.WriteFile(file, []byte("export default {}"), 0o644); err != nil {
		t.Fatal(err)
	}
	var asked []string
	var failure error
	f := &Files{
		WebDist:    t.TempDir(),
		Registered: func(r *http.Request) (bool, error) { return r.Header.Get("Cookie") == "ok", failure },
		PluginFile: func(id, hash, rel string) (string, bool) {
			asked = append(asked, id+"|"+hash+"|"+rel)
			return file, id == "hello" && hash == "0123456789abcdef" && rel == "web.js"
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
	w := get("/plugins/hello/0123456789abcdef/web.js", "ok")
	if w.Code != 200 || w.Body.String() != "export default {}" || w.Header().Get("Cache-Control") != "private, max-age=31536000, immutable" ||
		w.Header().Get("X-Content-Type-Options") != "nosniff" || w.Header().Get("Content-Type") != "text/javascript; charset=utf-8" {
		t.Errorf("%d %v %s", w.Code, w.Header(), w.Body)
	}
	for _, path := range []string{"/plugins/hello/0123456789abcdef/..%2Fhello%2Fweb.js", "/plugins/hello/0123456789abcdef/%E0%A4", "/plugins/hello"} {
		if w := get(path, "ok"); w.Code != 404 || w.Body.String() != "not found" {
			t.Errorf("%s: %d %s", path, w.Code, w.Body)
		}
	}
	if w := get("/plugins/hello/0123456789abcdef/web.js", ""); w.Code != 401 || w.Body.String() != "this browser is not registered" {
		t.Errorf("no cookie: %d %s", w.Code, w.Body)
	}
	failure = errors.New("db")
	if w := get("/plugins/hello/0123456789abcdef/web.js", "ok"); w.Code != 500 || w.Body.String() != "internal error" {
		t.Errorf("a failure: %d %s", w.Code, w.Body)
	}
	want := []string{"hello|0123456789abcdef|web.js", "hello|0123456789abcdef|../hello/web.js", "hello||"}
	if len(asked) != len(want) {
		t.Fatalf("%q", asked)
	}
	for i := range want {
		if asked[i] != want[i] {
			t.Errorf("%q", asked)
		}
	}
}
