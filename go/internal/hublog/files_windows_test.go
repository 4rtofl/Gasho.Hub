// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unsafe"

	"golang.org/x/sys/windows"
)

// What is otherwise on Windows: who may open the log's files, and files that others have open, which cannot be renamed
// over or removed.

const (
	system           = "S-1-5-18"
	administrators   = "S-1-5-32-544"
	users            = "S-1-5-32-545"
	trustedInstaller = "S-1-5-80-956008885-3418522649-1831038044-1853292631-2271478464"
)

func thisUser(t *testing.T) string {
	t.Helper()
	me, err := windows.GetCurrentProcessToken().GetTokenUser()
	if err != nil {
		t.Fatal(err)
	}
	return me.User.Sid.String()
}

// security is whose path is and who may open it, as Windows has it: not by package sys, whose view of it is checked here.
func security(t *testing.T, path string) *windows.SECURITY_DESCRIPTOR {
	t.Helper()
	sd, err := windows.GetNamedSecurityInfo(path, windows.SE_FILE_OBJECT, windows.OWNER_SECURITY_INFORMATION|windows.DACL_SECURITY_INFORMATION)
	if err != nil {
		t.Fatalf("%s: %v", path, err)
	}
	return sd
}

// letIn is who the list of path lets in.
func letIn(t *testing.T, path string) (who []string) {
	t.Helper()
	dacl, _, err := security(t, path).DACL()
	if err != nil || dacl == nil {
		t.Fatalf("%s lets in everybody (%v)", path, err)
	}
	for i := range uint32(dacl.AceCount) {
		var ace *windows.ACCESS_ALLOWED_ACE
		if err := windows.GetAce(dacl, i, &ace); err != nil {
			t.Fatal(err)
		}
		who = append(who, (*windows.SID)(unsafe.Pointer(&ace.SidStart)).String())
	}
	slices.Sort(who)
	return slices.Compact(who)
}

// alone fails the test for each of paths that lets in another than this user and the system.
func alone(t *testing.T, paths ...string) {
	t.Helper()
	want := []string{thisUser(t), system}
	slices.Sort(want)
	for _, path := range paths {
		same(t, path+" lets in", letIn(t, path), want)
	}
}

func icacls(t *testing.T, args ...string) {
	t.Helper()
	if out, err := exec.Command("icacls", args...).CombinedOutput(); err != nil {
		t.Fatalf("icacls %q: %v: %s", args, err, out)
	}
}

// grant lets every user of the machine into path, as by hand.
func grant(t *testing.T, path, rights string) {
	t.Helper()
	icacls(t, path, "/grant", "*"+users+":"+rights)
}

// folderFor makes a folder that is there before the log, and lets in this user, the system and others.
func folderFor(t *testing.T, others ...string) string {
	t.Helper()
	dir := filepath.Join(t.TempDir(), "作業 の フォルダー")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	who, list := append([]string{thisUser(t), system}, others...), "D:P"
	for _, sid := range who {
		list += "(A;OICI;FA;;;" + sid + ")"
	}
	sd, err := windows.SecurityDescriptorFromString(list)
	if err != nil {
		t.Fatal(err)
	}
	dacl, _, err := sd.DACL()
	if err != nil {
		t.Fatal(err)
	}
	if err := windows.SetNamedSecurityInfo(dir, windows.SE_FILE_OBJECT, windows.DACL_SECURITY_INFORMATION|windows.PROTECTED_DACL_SECURITY_INFORMATION, nil, nil, dacl, nil); err != nil {
		t.Fatal(err)
	}
	slices.Sort(who)
	same(t, "the folder lets in", letIn(t, dir), who)
	return dir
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

// A folder that is there before and lets others in is not written to, and nothing of it is changed: neither who may open
// it and what is in it, nor what is in it. gasho-hub says so once, and how to put it right, and goes on without files.
func TestAFolderThatLetsOthersInIsLeftAsItIs(t *testing.T) {
	for name, c := range map[string]struct {
		made func(t *testing.T) string
		says string
	}{
		"the users": {func(t *testing.T) string { return folderFor(t, users) }, users},
		"the users, to read": {func(t *testing.T) string {
			dir := folderFor(t)
			grant(t, dir, "(OI)(CI)R")
			return dir
		}, users},
		"the installer of Windows": {func(t *testing.T) string { return folderFor(t, trustedInstaller) }, trustedInstaller},
		"as its owner": {func(t *testing.T) string {
			dir := folderFor(t)
			icacls(t, dir, "/setowner", "*"+users)
			return dir
		}, users},
	} {
		t.Run(name, func(t *testing.T) {
			dir := c.made(t)
			put(t, dir, "notes.txt", []byte("of others"))
			paths := append(inDir(dir, "notes.txt"), dir)
			var before []string
			for _, path := range paths {
				before = append(before, security(t, path).String())
			}
			t.Setenv("GASHO_HUB_RUNLOG", dir)
			var stderr bytes.Buffer
			restore := WriteTo(&stderr)
			defer restore()
			end := Begin()
			Log("a line")
			Log("another")
			end()
			lines := strings.Split(strings.TrimSpace(stderr.String()), "\n")
			if len(lines) != 3 || !strings.Contains(lines[0], dir) || !strings.Contains(lines[0], c.says) || !strings.Contains(lines[0], "GASHO_HUB_RUNLOG") ||
				lines[1] != "[gasho-hub] a line" || lines[2] != "[gasho-hub] another" {
				t.Errorf("standard error: %s", &stderr)
			}
			same(t, "files", names(t, dir), []string{"notes.txt"})
			if _, err := os.Lstat(filepath.Join(dir, ".new")); err == nil {
				t.Error("there is a .new")
			}
			for i, path := range paths {
				if now := security(t, path).String(); now != before[i] {
					t.Errorf("%s was %s, and is %s", path, before[i], now)
				}
			}
		})
	}
}

// One that lets in this user, the system and the administrators, who can take any file all the same, is written to as it
// is.
func TestAFolderOfThisUserAndTheAdministratorsIsWrittenTo(t *testing.T) {
	dir := folderFor(t, administrators)
	put(t, dir, "notes.txt", []byte("mine"))
	before := security(t, dir).String()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
	if !f.Write(LevelInfo, "x", "a") {
		t.Fatal(f.why)
	}
	if now := security(t, dir).String(); now != before {
		t.Errorf("it was %s, and is %s", before, now)
	}
	for _, path := range inDir(dir, ".new", "20270102-000.jsonl") {
		for _, who := range letIn(t, path) {
			if who != thisUser(t) && who != system && who != administrators {
				t.Errorf("%s lets in %s", path, who)
			}
		}
	}
}

// A file that lets others in by itself is not written to, though its folder does not.
func TestAFileThatLetsOthersInIsNotWrittenTo(t *testing.T) {
	dir := folderFor(t)
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("theirs")))
	grant(t, filepath.Join(dir, "20270102-000.jsonl"), "M")
	openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{}).Write(LevelInfo, "x", "a")
	same(t, "the one open to others", texts(t, filepath.Join(dir, "20270102-000.jsonl")), []string{"theirs"})
	same(t, "the one written to", texts(t, filepath.Join(dir, "20270102-001.jsonl")), []string{"a"})
	alone(t, inDir(dir, "20270102-001.jsonl")...)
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
	content, size, broken, err := NewReader(dir).open(segmentName{"20270101", 0})
	if err != nil || broken != nil {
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
