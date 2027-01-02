// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"golang.org/x/sys/windows"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// What is otherwise on Windows: who may open the log's files, and files that others have open, which cannot be renamed
// over or removed.

// alone fails the test for each of paths that is not this user's alone (and the system's).
func alone(t *testing.T, paths ...string) {
	t.Helper()
	for _, path := range paths {
		if own, err := sys.Own(path); err != nil || !own {
			t.Errorf("%s lets in others (%v)", path, err)
		}
	}
}

// grant lets every user of the machine into path, as by hand.
func grant(t *testing.T, path, rights string) {
	t.Helper()
	if out, err := exec.Command("icacls", path, "/grant", "*S-1-5-32-545:"+rights).CombinedOutput(); err != nil {
		t.Fatalf("icacls: %v: %s", err, out)
	}
	if own, err := sys.Own(path); err != nil || own {
		t.Fatalf("%s is this user's alone still (%v)", path, err)
	}
}

func inDir(dir string, names ...string) (paths []string) {
	for _, name := range names {
		paths = append(paths, filepath.Join(dir, name))
	}
	return paths
}

// The folder, those made above it, and every file in it, compressed or not, are this user's alone.
func TestTheLogIsThisUsersAlone(t *testing.T) {
	above := t.TempDir()
	grant(t, above, "(OI)(CI)M")
	dir, c := filepath.Join(above, "gasho", "logs", "gasho-hub"), newClock("2027-01-01T12:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	c.add(day)
	f.Write(LevelInfo, "x", "b")
	sweep(t, f)
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl"})
	alone(t, filepath.Join(above, "gasho"), filepath.Join(above, "gasho", "logs"), dir)
	alone(t, inDir(dir, ".new", ".sweep", "20270101-000.jsonl.gz", "20270102-000.jsonl")...)
}

// A folder that lets others in is made this user's alone, with what is in it; a file that lets them in by itself is not
// written to.
func TestAFolderThatLetsOthersInIsNarrowed(t *testing.T) {
	dir, c := filepath.Join(t.TempDir(), "logs"), newClock("2027-01-02T00:00:00Z")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	grant(t, dir, "(OI)(CI)M")
	put(t, dir, "20270101-000.jsonl.gz", zipped(lineOf("old")))
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("theirs")))
	grant(t, filepath.Join(dir, "20270102-000.jsonl"), "M")
	openAt(t, dir, c, Limits{}).Write(LevelInfo, "x", "a")
	alone(t, dir)
	alone(t, inDir(dir, ".new", "20270101-000.jsonl.gz", "20270102-001.jsonl")...)
	same(t, "the one open to others", texts(t, filepath.Join(dir, "20270102-000.jsonl")), []string{"theirs"})
	same(t, "the one written to", texts(t, filepath.Join(dir, "20270102-001.jsonl")), []string{"a"})
}

// held opens a file as most programs do (Get-Content, an editor): others may read and write it, and not remove it.
func held(t *testing.T, path string) *os.File {
	t.Helper()
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		t.Fatal(err)
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE, nil, windows.OPEN_EXISTING, 0, 0)
	if err != nil {
		t.Fatal(err)
	}
	f := os.NewFile(uintptr(h), path)
	t.Cleanup(func() { f.Close() })
	return f
}

// While a program reads the file of the day before, the log goes on, nothing is said to fail, and no line is lost or
// there twice; the file is compressed and removed by the tidying after it was closed.
func TestAFileThatAProgramReadsIsTidiedLater(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-01T12:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	reading := held(t, filepath.Join(dir, "20270101-000.jsonl"))
	c.add(day)
	f.Write(LevelInfo, "x", "b")
	for range 2 {
		if r := sweep(t, f); r.Sealed != 0 {
			t.Errorf("%+v", r)
		}
		for _, name := range names(t, dir) {
			if strings.HasSuffix(name, ".tmp") {
				t.Errorf("%s is left", name)
			}
		}
		same(t, "the lines", readAll(t, NewReader(dir), Query{}), []string{"b", "a"})
	}
	f.Write(LevelInfo, "x", "c")
	reading.Close()
	if r := sweep(t, f); r.Sealed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl"})
	same(t, "the lines", readAll(t, NewReader(dir), Query{}), []string{"c", "b", "a"})
}

// So it is of one past its days; the others go.
func TestACompressedFileThatAProgramReadsGoesLater(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-03-01T12:00:00Z")
	put(t, dir, "20270101-000.jsonl.gz", zipped(lineOf("old")))
	put(t, dir, "20270102-000.jsonl.gz", zipped(lineOf("old")))
	f := openAt(t, dir, c, Limits{})
	reading := held(t, filepath.Join(dir, "20270101-000.jsonl.gz"))
	if r := sweep(t, f); r.Removed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz"})
	reading.Close()
	if r := sweep(t, f); r.Removed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{})
}

// The log's own reader has a file open in a way that lets it be compressed and removed meanwhile, and reads it to its end.
func TestTheReaderKeepsNoFileFromBeingTidied(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-01T12:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	c.add(day)
	f.Write(LevelInfo, "x", "b")
	content, size, whole, err := NewReader(dir).open(segmentName{"20270101", 0})
	if err != nil || !whole {
		t.Fatal(err)
	}
	defer content.Close()
	if r := sweep(t, f); r.Sealed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl"})
	b := make([]byte, size)
	if _, err := content.ReadAt(b, 0); err != nil || !strings.Contains(string(b), `"text":"a"`) {
		t.Errorf("%q %v", b, err)
	}
}

// The file being written can be read by every program, but neither removed nor taken by another gasho-hub; the lock of it
// ends with the process that had it, however that ends (TestAPanicIsInTheLogOfTheNextStart of cmd/gasho-hub).
func TestTheFileBeingWrittenIsReadAndNotRemoved(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	path := filepath.Join(dir, "20270102-000.jsonl")
	held(t, path)
	same(t, "read by another", texts(t, path), []string{"a"})
	if err := os.Remove(path); !errors.Is(err, windows.ERROR_SHARING_VIOLATION) {
		t.Errorf("removed: %v", err)
	}
	other := openAt(t, dir, c, Limits{})
	other.Write(LevelInfo, "x", "b")
	f.Write(LevelInfo, "x", "c")
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl", "20270102-001.jsonl"})
	same(t, "the first", texts(t, path), []string{"a", "c"})
}
