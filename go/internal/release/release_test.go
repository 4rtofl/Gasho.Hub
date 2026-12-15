// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package release

import (
	"archive/tar"
	"bytes"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestAManifestSaysItsVersionAndPlainFilesOnly(t *testing.T) {
	sha := strings.Repeat("a", 64)
	m, err := ParseManifest(`{"version":"1.0.1","platforms":{"linux-x64":{"file":"gasho-hub-linux-x64.tar.gz","sha256":"`+sha+`","size":10}}}`, "1.0.1")
	if err != nil || m.Platforms["linux-x64"] != (Asset{File: "gasho-hub-linux-x64.tar.gz", SHA256: sha, Size: 10}) {
		t.Fatal(m, err)
	}
	for text, want := range map[string]string{
		`{`:                    "manifest.json が JSON ではありません",
		`{"version":"latest"}`: "manifest.json に版がありません。",
		`{"version":"1.0.2"}`:  "manifest.json の版が 1.0.1 ではなく 1.0.2 でした。",
		`{"version":"1.0.1","platforms":{"x":{"file":"../x","sha256":"` + sha + `","size":1}}}`: "manifest.json の x の書き方が正しくありません。",
		`{"version":"1.0.1","platforms":{"x":{"file":"x","sha256":"ABC","size":1}}}`:            "manifest.json の x の書き方が正しくありません。",
		`{"version":"1.0.1","platforms":{"x":{"file":"x","sha256":"` + sha + `","size":1.5}}}`:  "manifest.json の x の書き方が正しくありません。",
		`{"version":"1.0.1","platforms":{"x":{"file":"x","sha256":"` + sha + `","size":0}}}`:    "manifest.json の x の書き方が正しくありません。",
		`{"version":"1.0.1","gashoWeb":"yes"}`:                                                  "manifest.json の gashoWeb の書き方が正しくありません。",
	} {
		if _, err := ParseManifest(text, "1.0.1"); err == nil || !strings.HasPrefix(err.Error(), want) {
			t.Errorf("%s: %v", text, err)
		}
	}
}

func TestAManifestSaysWhetherTheReleaseMovesToGashoWeb(t *testing.T) {
	for text, want := range map[string]bool{
		`{"version":"1.2.0","gashoWeb":true}`:  true,
		`{"version":"1.2.0","gashoWeb":false}`: false,
		`{"version":"1.2.0","gashoWeb":null}`:  false,
		`{"version":"1.2.0"}`:                  false,
	} {
		if m, err := ParseManifest(text, "1.2.0"); err != nil || m.GashoWeb != want {
			t.Errorf("%s: %v %v", text, m.GashoWeb, err)
		}
	}
}

func TestADownloadIsCheckedAgainstItsSizeAndSHA256(t *testing.T) {
	body := []byte("the tarball")
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/latest.json" {
			http.NotFound(w, r)
			return
		}
		_, _ = w.Write(body)
	}))
	defer srv.Close()
	sum := sha256.Sum256(body)
	good := Asset{File: "t", SHA256: hex.EncodeToString(sum[:]), Size: int64(len(body))}
	dir := t.TempDir()
	if err := Download(context.Background(), srv.URL+"/t", good, filepath.Join(dir, "1")); err != nil {
		t.Fatal(err)
	}
	for i, c := range []struct {
		a    Asset
		want string
	}{
		{Asset{SHA256: good.SHA256, Size: good.Size - 1}, "より大きいので、やめました。"},
		{Asset{SHA256: good.SHA256, Size: good.Size + 1}, "と合いません。"},
		{Asset{SHA256: strings.Repeat("0", 64), Size: good.Size}, "の SHA-256 が manifest.json と合いません"},
	} {
		if err := Download(context.Background(), srv.URL+"/t", c.a, filepath.Join(dir, string(rune('a'+i)))); err == nil || !strings.Contains(err.Error(), c.want) {
			t.Errorf("%d: %v", i, err)
		}
	}
	// No latest release yet (pre-releases only).
	if v, err := LatestVersion(context.Background(), srv.URL); v != "" || err != nil {
		t.Error(v, err)
	}
}

func tgz(t *testing.T, headers ...*tar.Header) string {
	var b bytes.Buffer
	gz := gzip.NewWriter(&b)
	w := tar.NewWriter(gz)
	for _, h := range headers {
		if err := w.WriteHeader(h); err != nil {
			t.Fatal(err)
		}
		if h.Size > 0 {
			_, _ = w.Write(bytes.Repeat([]byte("x"), int(h.Size)))
		}
	}
	_ = w.Close()
	_ = gz.Close()
	file := filepath.Join(t.TempDir(), "t.tar.gz")
	if err := os.WriteFile(file, b.Bytes(), 0o644); err != nil {
		t.Fatal(err)
	}
	return file
}

func TestAnUnpackStaysInItsFolder(t *testing.T) {
	into := t.TempDir()
	err := Unpack(tgz(t,
		&tar.Header{Name: "web/", Typeflag: tar.TypeDir, Mode: 0o755},
		&tar.Header{Name: "web/index.html", Typeflag: tar.TypeReg, Mode: 0o644, Size: 3},
		&tar.Header{Name: "gasho-hub", Typeflag: tar.TypeReg, Mode: 0o755, Size: 1},
		&tar.Header{Name: "web/latest", Typeflag: tar.TypeSymlink, Linkname: "index.html"},
	), into)
	if err != nil {
		t.Fatal(err)
	}
	if st, err := os.Stat(filepath.Join(into, "gasho-hub")); err != nil || st.Mode().Perm() != 0o755 {
		t.Error(st, err)
	}
	for _, h := range []*tar.Header{
		{Name: "../x", Typeflag: tar.TypeReg, Size: 1},
		{Name: "/x", Typeflag: tar.TypeReg, Size: 1},
		{Name: "l", Typeflag: tar.TypeSymlink, Linkname: "../../x"},
		{Name: "f", Typeflag: tar.TypeFifo},
	} {
		if err := Unpack(tgz(t, h), t.TempDir()); err == nil {
			t.Errorf("%s unpacked", h.Name)
		}
	}
	// Through a link it made, out of the folder.
	out := t.TempDir()
	if err := Unpack(tgz(t,
		&tar.Header{Name: "d", Typeflag: tar.TypeSymlink, Linkname: "."},
		&tar.Header{Name: "d/x", Typeflag: tar.TypeReg, Size: 1},
	), out); err == nil {
		t.Error("unpacked through a link")
	}
}
