// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package machinehost

import (
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"sync"
	"testing"
)

var markRE = regexp.MustCompile(`^[0-9a-f]{32}$`)

// The promise shared with the crate gasho-machine of Gasho.Daemon (4rtofl/Gasho.Daemon#641): the same file, and the
// same text in it. Whoever is first makes it, and the others read it.
func TestTheMarkIsTheOneOfWhoeverWasFirst(t *testing.T) {
	file := filepath.Join(t.TempDir(), ".local", "share", "gasho", "machine-mark")
	first, err := Mark(file)
	if err != nil || !markRE.MatchString(first) {
		t.Fatalf("made %q: %v", first, err)
	}
	if again, err := Mark(file); err != nil || again != first {
		t.Fatalf("read again %q, made %q: %v", again, first, err)
	}
	if left, err := os.ReadDir(filepath.Dir(file)); err != nil || len(left) != 1 {
		t.Fatalf("left beside it: %v %v", left, err)
	}
	// As gasho-daemon or gasho-senju wrote it.
	for _, text := range []string{"0123456789abcdef0123456789abcdef\n", "0123456789abcdef0123456789abcdef\r\n"} {
		if err := os.WriteFile(file, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		if got, err := Mark(file); err != nil || got != "0123456789abcdef0123456789abcdef" {
			t.Fatalf("%q: %q %v", text, got, err)
		}
	}
}

func TestThoseThatStartAtTheSameTimeGetTheSame(t *testing.T) {
	for range 20 {
		file := filepath.Join(t.TempDir(), "gasho", "machine-mark")
		marks := make([]string, 8)
		var all sync.WaitGroup
		for i := range marks {
			all.Go(func() { marks[i], _ = Mark(file) })
		}
		all.Wait()
		for _, m := range marks {
			if m != marks[0] || !markRE.MatchString(m) {
				t.Fatalf("%q", marks)
			}
		}
	}
}

func TestWhatIsNoMarkIsMadeAgain(t *testing.T) {
	file := filepath.Join(t.TempDir(), "machine-mark")
	for _, broken := range []string{"", "my-laptop\n", "0123456789ABCDEF0123456789ABCDEF"} {
		if err := os.WriteFile(file, []byte(broken), 0o600); err != nil {
			t.Fatal(err)
		}
		made, err := Mark(file)
		if err != nil || !markRE.MatchString(made) {
			t.Fatalf("%q: %q %v", broken, made, err)
		}
		if again, _ := Mark(file); again != made {
			t.Fatalf("%q: %q then %q", broken, made, again)
		}
	}
}

func TestTheFileIsUnderTheHomeFolderWhateverXDGSays(t *testing.T) {
	env := map[string]string{"HOME": "/home/x", "XDG_DATA_HOME": "/elsewhere", "LOCALAPPDATA": "/local"}
	want := filepath.Join("/home/x", ".local", "share", "gasho", "machine-mark")
	if runtime.GOOS == "windows" {
		want = filepath.Join("/local", "gasho", "machine-mark")
	}
	if got := FileIn(func(k string) string { return env[k] }); got != want {
		t.Fatalf("%q, want %q", got, want)
	}
	if got := FileIn(func(string) string { return "" }); got != "" {
		t.Fatalf("without a home folder: %q", got)
	}
}

func TestAMarkThatCannotBeKeptIsLeftOutAndTheOSIsTold(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, "file"), nil, 0o600); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"linux": "linux", "darwin": "macos", "windows": "windows"}[runtime.GOOS]
	for _, file := range []string{"", filepath.Join(dir, "file", "gasho", "machine-mark")} {
		if h := Of(file); h["mark"] != nil || h["os"] != want {
			t.Fatalf("%q: %v", file, h)
		}
	}
	if h := Of(filepath.Join(dir, "machine-mark")); !markRE.MatchString(h["mark"].(string)) || h["os"] != want {
		t.Fatalf("%v", h)
	}
}

func TestALinuxIsNamedByItsOSRelease(t *testing.T) {
	for text, want := range map[string]string{
		"PRETTY_NAME=\"Ubuntu 24.04.3 LTS\"\nNAME=\"Ubuntu\"\nVERSION_ID=\"24.04\"\n": "Ubuntu",
		"ID=arch\nNAME='Arch Linux'\n": "Arch Linux",
		"NAME=Fedora\n":                "Fedora",
		"NAME=\n":                      "",
		"ID=x\n":                       "",
		"NAME=" + strings.Repeat("x", 500) + "\n": strings.Repeat("x", 60),
	} {
		if got := osNameIn(text); got != want {
			t.Errorf("%q: %q, want %q", text, got, want)
		}
	}
}
