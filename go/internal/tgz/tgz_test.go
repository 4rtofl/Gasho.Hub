// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package tgz

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
)

func header(name string, kind byte, size int) []byte {
	h := make([]byte, block)
	copy(h, name)
	copy(h[100:], "0000644")
	copy(h[124:], fmt.Sprintf("%011o", size))
	h[156] = kind
	copy(h[257:], "ustar")
	var sum uint64
	for i, b := range h {
		if i >= 148 && i < 156 {
			sum += 0x20
		} else {
			sum += uint64(b)
		}
	}
	copy(h[148:], fmt.Sprintf("%06o\x00", sum))
	return h
}

type entry struct {
	name string
	kind byte
	data []byte
}

func gz(t *testing.T, tar []byte) []byte {
	t.Helper()
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	if _, err := w.Write(tar); err != nil {
		t.Fatal(err)
	}
	if err := w.Close(); err != nil {
		t.Fatal(err)
	}
	return b.Bytes()
}

func tgzOf(t *testing.T, entries ...entry) []byte {
	t.Helper()
	var tar []byte
	for _, e := range entries {
		tar = append(tar, header(e.name, e.kind, len(e.data))...)
		tar = append(tar, e.data...)
		tar = append(tar, make([]byte, (block-len(e.data)%block)%block)...)
	}
	return gz(t, append(tar, make([]byte, 2*block)...))
}

func pax(records ...[2]string) []byte {
	var out strings.Builder
	for _, r := range records {
		body := fmt.Sprintf(" %s=%s\n", r[0], r[1])
		n := len(body) + 1
		for len(fmt.Sprint(n)+body) != n {
			n = len(fmt.Sprint(n) + body)
		}
		fmt.Fprintf(&out, "%d%s", n, body)
	}
	return []byte(out.String())
}

var limits = Limits{MaxBytes: 1024 * 1024, MaxFiles: 50}

// apps/hub/test/catalog.test.ts:61 (4rtofl/Gasho.Legacy 3cbef57); src/tar.rs.
func TestReadReadsFilesAndFoldersAndRefusesLinksOddPathsAndArchivesOverTheLimits(t *testing.T) {
	a, err := Read(tgzOf(t,
		entry{"./", '5', nil},
		entry{"./assets/", '5', nil},
		entry{"./web.js", '0', []byte("export {}")},
		entry{"./assets/a.js", '0', []byte("a")},
	), limits)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Equal(a.Dirs, []string{"assets"}) {
		t.Errorf("dirs %v", a.Dirs)
	}
	if len(a.Files) != 2 || a.Files[0].Path != "web.js" || string(a.Files[0].Data) != "export {}" ||
		a.Files[1].Path != "assets/a.js" || string(a.Files[1].Data) != "a" {
		t.Errorf("files %v", a.Files)
	}
	// A long name in a pax header.
	long := strings.Repeat("d", 120) + "/x.js"
	a, err = Read(tgzOf(t, entry{"PaxHeader", 'x', pax([2]string{"path", long})}, entry{"short", '0', []byte("x")}), limits)
	if err != nil || a.Files[0].Path != long {
		t.Errorf("%v %v", a, err)
	}

	has := func(data []byte, part string) {
		t.Helper()
		_, err := Read(data, limits)
		if err == nil || !strings.Contains(err.Error(), part) {
			t.Errorf("%v should say %q", err, part)
		}
	}
	has(tgzOf(t, entry{"/etc/passwd", '0', []byte("x")}), "パス")
	has(tgzOf(t, entry{"../up.js", '0', []byte("x")}), "パス")
	has(tgzOf(t, entry{"a/../../b", '0', []byte("x")}), "パス")
	has(tgzOf(t, entry{"link", '2', nil}), "リンク")
	has(tgzOf(t, entry{"hard", '1', nil}), "リンク")
	has(tgzOf(t, entry{"fifo", '6', nil}), "ふつうのファイル")
	has(tgzOf(t, entry{"a.js", '0', []byte("1")}, entry{"a.js", '0', []byte("2")}), "2回")
	has(tgzOf(t, entry{"a", '0', []byte("1")}, entry{"a/b", '0', []byte("2")}), "同じ名前")
	has(tgzOf(t, entry{"big", '0', make([]byte, limits.MaxBytes+1)}), "大きすぎ")
	var many []entry
	for i := 0; i <= limits.MaxFiles; i++ {
		many = append(many, entry{fmt.Sprintf("f%d", i), '0', []byte("x")})
	}
	has(tgzOf(t, many...), "多すぎ")
	has([]byte("not gzip"), "gzip")
	// The checksum no longer fits.
	broken := header("a.js", '0', 1)
	broken[0] = 'b'
	has(gz(t, append(broken, make([]byte, 3*block)...)), "壊れて")
}

func TestTheMessagesOfWhatIsRefused(t *testing.T) {
	small := Limits{MaxBytes: 1000, MaxFiles: 10}
	for _, c := range []struct {
		data []byte
		want string
	}{
		{tgzOf(t, entry{"x", '2', nil}), "アーカイブにリンクがあります（x）。"},
		{tgzOf(t, entry{"../x", '0', nil}), "展開できないパスがあります（../x）。"},
		{[]byte("nope"), "gzip のファイルとして読めません。"},
		{tgzOf(t, entry{"a", '0', []byte("1")}, entry{"a/b", '0', []byte("2")}), "ファイルとフォルダーが同じ名前です（a）。"},
	} {
		if _, err := Read(c.data, small); err == nil || err.Error() != c.want {
			t.Errorf("%v, want %s", err, c.want)
		}
	}
}

// apps/hub/test/catalog.test.ts:91 (4rtofl/Gasho.Legacy 3cbef57): what tar makes of a dist folder. Skipped without tar.
func TestReadReadsWhatTarMakesOfADistFolder(t *testing.T) {
	if _, err := exec.LookPath("tar"); err != nil {
		t.Skip("no tar")
	}
	dir := t.TempDir()
	long := strings.Repeat("n", 110) + ".js"
	dist := filepath.Join(dir, "dist")
	if err := os.MkdirAll(filepath.Join(dist, "assets"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "gasho-plugin.json"), []byte("{}"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dist, "assets", long), []byte("chunk"), 0o644); err != nil {
		t.Fatal(err)
	}
	out := filepath.Join(dir, "p.tgz")
	// By its name alone: to GNU tar, the C: of a file on Windows is a machine.
	cmd := exec.Command("tar", "-czf", filepath.Base(out), "-C", filepath.Base(dist), ".")
	cmd.Dir = dir
	// Without COPYFILE_DISABLE, macOS's tar adds the files' extended attributes as "._" files.
	cmd.Env = append(os.Environ(), "COPYFILE_DISABLE=1")
	if b, err := cmd.CombinedOutput(); err != nil {
		t.Fatalf("%v: %s", err, b)
	}
	data, err := os.ReadFile(out)
	if err != nil {
		t.Fatal(err)
	}
	a, err := Read(data, limits)
	if err != nil {
		t.Fatal(err)
	}
	var files []string
	for _, f := range a.Files {
		files = append(files, f.Path)
	}
	slices.Sort(files)
	if !slices.Equal(files, []string{"assets/" + long, "gasho-plugin.json"}) {
		t.Errorf("%v", files)
	}
}
