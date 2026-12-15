// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package release is the releases of gasho-hub as gasho.4rtofl.org/hub/ gives them (infra/install), for the update
// (package selfupdate): src/release.rs of the Rust gasho-hub, as gasho-daemon reads its own.
//
//	<base>/latest.json                       the latest release's manifest.json (404 while there are pre-releases only)
//	<base>/<version>/manifest.json           { version, gashoWeb?, platforms: { <machine>: { file, sha256, size } } }
//	<base>/<version>/<file>                  the tarball of a machine: a redirect to GitHub, which redirects again
//
// <base> is GASHO_HUB_RELEASES (install.ReleasesBase). A tarball is downloaded beside the versions, checked against its
// size and SHA-256 in the manifest, and unpacked; nothing is put in place before all of it is checked. They are read
// with net/http, as the Rust gasho-hub reads them with ureq rather than Laravel's client: a tarball is streamed to its
// file, not held in memory.
package release

import (
	"archive/tar"
	"bufio"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

const (
	// jsonTimeout is how long reading a manifest may take.
	jsonTimeout = 60 * time.Second
	// DownloadTimeout is how long downloading a tarball may take, redirects included.
	DownloadTimeout = 10 * time.Minute
	// jsonLimit: a manifest is a few hundred bytes; past this it is no manifest.
	jsonLimit = 1024 * 1024
	// tarballLimit: a tarball is some tens of MB; a manifest that says more is not believed.
	tarballLimit = 1024 * 1024 * 1024
)

// Manifest is a release's manifest.json.
type Manifest struct {
	Version string
	// GashoWeb: the release serves no screen and moves to its own port, gasho-web taking 7740 (4rtofl/Gasho.Epic#4);
	// an update to it from a version that serves the screen first gets gasho-web ready (package webrelease).
	GashoWeb  bool
	Platforms map[string]Asset
}

// Asset is the tarball of a machine, as the manifest gives it.
type Asset struct {
	File   string
	SHA256 string
	Size   int64
}

func request(ctx context.Context, url string) (*http.Request, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", "gasho-hub/"+version.Version)
	return req, nil
}

// getText is what GET url gave: the body, or false for 404.
func getText(ctx context.Context, url string) (string, bool, error) {
	ctx, cancel := context.WithTimeout(ctx, jsonTimeout)
	defer cancel()
	req, err := request(ctx, url)
	if err != nil {
		return "", false, fmt.Errorf("%s を読めませんでした：%v", url, err)
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return "", false, fmt.Errorf("%s を読めませんでした：%v", url, err)
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case 200:
	case 404:
		return "", false, nil
	default:
		return "", false, fmt.Errorf("%s を読めませんでした：HTTP %d", url, res.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(res.Body, jsonLimit+1))
	if err != nil {
		return "", false, fmt.Errorf("%s を読めませんでした：%v", url, err)
	}
	if len(body) > jsonLimit {
		return "", false, fmt.Errorf("%s を読めませんでした：大きすぎます", url)
	}
	return string(body), true, nil
}

// ParseManifest reads a manifest.json. want, when not "", is the version it must say.
func ParseManifest(text, want string) (Manifest, error) {
	var v map[string]any
	if err := json.Unmarshal([]byte(text), &v); err != nil {
		return Manifest{}, fmt.Errorf("manifest.json が JSON ではありません：%v", err)
	}
	said, _ := v["version"].(string)
	if !latest.IsVersion(said) {
		return Manifest{}, errors.New("manifest.json に版がありません。")
	}
	if want != "" && said != want {
		return Manifest{}, fmt.Errorf("manifest.json の版が %s ではなく %s でした。", want, said)
	}
	m := Manifest{Version: said, Platforms: map[string]Asset{}}
	if g, ok := v["gashoWeb"]; ok && g != nil {
		b, isBool := g.(bool)
		if !isBool {
			return Manifest{}, errors.New("manifest.json の gashoWeb の書き方が正しくありません。")
		}
		m.GashoWeb = b
	}
	platforms, _ := v["platforms"].(map[string]any)
	names := make([]string, 0, len(platforms))
	for name := range platforms {
		names = append(names, name)
	}
	sort.Strings(names)
	for _, name := range names {
		p, _ := platforms[name].(map[string]any)
		file, _ := p["file"].(string)
		sha, _ := p["sha256"].(string)
		size, sizeOK := p["size"].(float64)
		// The file is a name in the release's folder: part of a URL and of a path.
		plain := file != "" && !strings.HasPrefix(file, ".")
		for i := 0; plain && i < len(file); i++ {
			c := file[i]
			plain = c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '.' || c == '-' || c == '_'
		}
		hexOK := len(sha) == 64
		for i := 0; hexOK && i < len(sha); i++ {
			c := sha[i]
			hexOK = c >= '0' && c <= '9' || c >= 'a' && c <= 'f'
		}
		whole := sizeOK && size == float64(int64(size)) && size > 0 && size <= tarballLimit
		if !plain || !hexOK || !whole {
			return Manifest{}, fmt.Errorf("manifest.json の %s の書き方が正しくありません。", name)
		}
		m.Platforms[name] = Asset{File: file, SHA256: sha, Size: int64(size)}
	}
	return m, nil
}

// LatestVersion is the latest release's version (<base>/latest.json), or "" when no release is the latest yet
// (pre-releases only).
func LatestVersion(ctx context.Context, base string) (string, error) {
	url := base + "/latest.json"
	text, ok, err := getText(ctx, url)
	if err != nil || !ok {
		return "", err
	}
	m, err := ParseManifest(text, "")
	if err != nil {
		return "", fmt.Errorf("%s: %v", url, err)
	}
	return m.Version, nil
}

// FetchLatest is the latest release's manifest (<base>/latest.json); false when no release is the latest yet (404:
// pre-releases only, or none).
func FetchLatest(ctx context.Context, base string) (Manifest, bool, error) {
	url := base + "/latest.json"
	text, ok, err := getText(ctx, url)
	if err != nil || !ok {
		return Manifest{}, false, err
	}
	m, err := ParseManifest(text, "")
	if err != nil {
		return Manifest{}, false, fmt.Errorf("%s: %v", url, err)
	}
	return m, true, nil
}

// FetchManifest is the manifest of version (<base>/<version>/manifest.json).
func FetchManifest(ctx context.Context, base, version string) (Manifest, error) {
	url := base + "/" + version + "/manifest.json"
	text, ok, err := getText(ctx, url)
	if err != nil {
		return Manifest{}, err
	}
	if !ok {
		return Manifest{}, fmt.Errorf("Gasho サーバー %s のリリースがありません（%s が 404）。", version, url)
	}
	m, err := ParseManifest(text, version)
	if err != nil {
		return Manifest{}, fmt.Errorf("%s: %v", url, err)
	}
	return m, nil
}

// AssetURL is the URL of a release's tarball.
func AssetURL(base, version string, a Asset) string { return base + "/" + version + "/" + a.File }

// Download downloads url into to (a new file), following redirects, and checks it against the asset's size and
// SHA-256. A download that is cut off, longer or shorter, or whose SHA-256 differs fails; the caller removes to.
func Download(ctx context.Context, url string, a Asset, to string) error {
	failed := func(e any) error { return fmt.Errorf("%s を取れませんでした：%v", url, e) }
	ctx, cancel := context.WithTimeout(ctx, DownloadTimeout)
	defer cancel()
	req, err := request(ctx, url)
	if err != nil {
		return failed(err)
	}
	// The bytes as the release has them: the SHA-256 is theirs.
	req.Header.Set("Accept-Encoding", "identity")
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return failed(err)
	}
	defer res.Body.Close()
	if res.StatusCode == 404 {
		return fmt.Errorf("%s がありません（404）。", url)
	}
	if res.StatusCode != 200 {
		return failed(fmt.Sprintf("HTTP %d", res.StatusCode))
	}
	file, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o644)
	if err != nil {
		return fmt.Errorf("%s: %v", to, pathErr(err))
	}
	defer file.Close()
	hash := sha256.New()
	var got int64
	buf := make([]byte, 64*1024)
	body := io.LimitReader(res.Body, a.Size+1)
	for {
		n, err := body.Read(buf)
		if n > 0 {
			got += int64(n)
			if got > a.Size {
				return fmt.Errorf("%s が manifest.json の大きさ（%d バイト）より大きいので、やめました。", url, a.Size)
			}
			hash.Write(buf[:n])
			if _, err := file.Write(buf[:n]); err != nil {
				return fmt.Errorf("%s: %v", to, pathErr(err))
			}
		}
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return failed(fmt.Sprintf("途中で切れました（%d バイト）：%v", got, err))
		}
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("%s: %v", to, pathErr(err))
	}
	if got != a.Size {
		return fmt.Errorf("%s の大きさが %d バイトで、manifest.json の %d バイトと合いません。", url, got, a.Size)
	}
	if sum := hex.EncodeToString(hash.Sum(nil)); sum != a.SHA256 {
		return fmt.Errorf("%s の SHA-256 が manifest.json と合いません（%s、manifest.json は %s）。", url, sum, a.SHA256)
	}
	return nil
}

func pathErr(err error) error {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err
	}
	return err
}

// Unpack unpacks a release's tarball (gzipped) into into, an empty folder: its folders, files (with their mode) and
// links. An entry that would land outside it (an absolute path, "..", a link that leads out), one already there, and
// any other kind of entry are refused.
func Unpack(tarball, into string) error {
	failed := func(e any) error { return fmt.Errorf("%s を展開できませんでした：%v", tarball, e) }
	f, err := os.Open(tarball)
	if err != nil {
		return fmt.Errorf("%s: %v", tarball, pathErr(err))
	}
	defer f.Close()
	gz, err := gzip.NewReader(bufio.NewReader(f))
	if err != nil {
		return failed(err)
	}
	r := tar.NewReader(gz)
	for {
		h, err := r.Next()
		if errors.Is(err, io.EOF) {
			return nil
		}
		if err != nil {
			return failed(err)
		}
		name := filepath.Clean(filepath.FromSlash(h.Name))
		if name == "." {
			continue
		}
		if filepath.IsAbs(name) || name == ".." || strings.HasPrefix(name, ".."+string(filepath.Separator)) {
			return failed(fmt.Sprintf("%s は展開先の外を指しています", h.Name))
		}
		target := filepath.Join(into, name)
		// Through no link the archive made: each folder above it is a real folder inside.
		if err := insideFolders(into, name); err != nil {
			return failed(err)
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if err := os.MkdirAll(target, 0o755); err != nil {
				return failed(err)
			}
		case tar.TypeReg:
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return failed(err)
			}
			out, err := os.OpenFile(target, os.O_WRONLY|os.O_CREATE|os.O_EXCL, os.FileMode(h.Mode)&0o777)
			if err != nil {
				return failed(err)
			}
			_, err = io.Copy(out, r)
			if cerr := out.Close(); err == nil {
				err = cerr
			}
			if err != nil {
				return failed(err)
			}
		case tar.TypeSymlink:
			link := filepath.Clean(filepath.Join(filepath.Dir(name), filepath.FromSlash(h.Linkname)))
			if filepath.IsAbs(h.Linkname) || link == ".." || strings.HasPrefix(link, ".."+string(filepath.Separator)) {
				return failed(fmt.Sprintf("%s のリンクの先が展開先の外です", h.Name))
			}
			if err := os.MkdirAll(filepath.Dir(target), 0o755); err != nil {
				return failed(err)
			}
			if err := os.Symlink(h.Linkname, target); err != nil {
				return failed(err)
			}
		default:
			return failed(fmt.Sprintf("%s はファイルでもフォルダーでもありません", h.Name))
		}
	}
}

// insideFolders checks that the folders above name in into are no links.
func insideFolders(into, name string) error {
	dir := into
	parts := strings.Split(filepath.Dir(name), string(filepath.Separator))
	for _, p := range parts {
		if p == "." {
			continue
		}
		dir = filepath.Join(dir, p)
		st, err := os.Lstat(dir)
		if errors.Is(err, os.ErrNotExist) {
			return nil
		}
		if err != nil {
			return err
		}
		if st.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("%s はリンクの中を指しています", name)
		}
	}
	return nil
}
