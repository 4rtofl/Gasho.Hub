// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sys_test

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// Gasho.Hub#469 3: a version is switched to by where the link leads alone, in a folder with a space and Japanese in its
// name too, and there is a link at every moment.
func TestALinkToAFolderIsPointedElsewhere(t *testing.T) {
	root := filepath.Join(t.TempDir(), "利用者 の フォルダー")
	for _, v := range []string{"1.0.0", "1.1.0"} {
		if err := sys.MkdirAll(filepath.Join(root, "versions", v)); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(root, "versions", v, "version"), []byte(v), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	link := filepath.Join(root, "current")
	for _, v := range []string{"1.0.0", "1.1.0", "1.0.0"} {
		if err := sys.SetLink(filepath.Join("versions", v), link); err != nil {
			t.Fatalf("SetLink to %s: %v", v, err)
		}
		if b, err := os.ReadFile(filepath.Join(link, "version")); err != nil || string(b) != v {
			t.Errorf("through the link to %s: %q, %v", v, b, err)
		}
		if to, err := os.Readlink(link); err != nil || filepath.Base(to) != v {
			t.Errorf("the link leads to %q, %v; want %s", to, err, v)
		}
		want, err := sys.RealPath(filepath.Join(root, "versions", v, "version"))
		if err != nil {
			t.Fatal(err)
		}
		if real, err := sys.RealPath(filepath.Join(link, "version")); err != nil || real != want {
			t.Errorf("RealPath through the link: %q, %v; want %q", real, err, want)
		}
	}
	if !sys.IsLink(link) || sys.IsLink(filepath.Join(root, "versions")) || sys.IsLink(filepath.Join(root, "nowhere")) {
		t.Error("IsLink does not tell a link from a folder")
	}
	// Taken away, the link alone goes.
	if err := os.Remove(link); err != nil {
		t.Fatal(err)
	}
	if _, err := os.Stat(filepath.Join(root, "versions", "1.0.0", "version")); err != nil {
		t.Errorf("what the link led to went with it: %v", err)
	}
	// What is there and is no link is not taken for one.
	if err := os.WriteFile(link, nil, 0o644); err != nil {
		t.Fatal(err)
	}
}

func TestRenameReplacesAFile(t *testing.T) {
	dir := t.TempDir()
	from, to := filepath.Join(dir, "a"), filepath.Join(dir, "b")
	for _, f := range []string{from, to} {
		if err := os.WriteFile(f, []byte(f), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	if err := sys.Rename(from, to); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(to); string(b) != from {
		t.Errorf("%s holds %q", to, b)
	}
}

// RemoveTree takes a folder away whole.
func TestRemoveTree(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "1.0.0")
	if err := os.MkdirAll(filepath.Join(dir, "a"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := sys.RemoveTree(dir); err != nil {
		t.Fatal(err)
	}
	if left, _ := os.ReadDir(filepath.Dir(dir)); len(left) != 0 {
		t.Errorf("left: %v", left)
	}
}
