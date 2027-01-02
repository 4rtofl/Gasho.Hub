// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sys_test

import (
	"errors"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"strings"
	"testing"
	"time"
	"unsafe"

	"golang.org/x/sys/windows"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// TestMain: with sleepEnv, this test binary is a program that sleeps, and starts another that does.
const sleepEnv = "GASHO_TEST_SLEEP"

func TestMain(m *testing.M) {
	switch os.Getenv(sleepEnv) {
	case "parent":
		c := exec.Command(os.Args[0])
		c.Env = append(os.Environ(), sleepEnv+"=child")
		c.Stdout = os.Stdout
		if err := c.Start(); err != nil {
			os.Exit(3)
		}
		time.Sleep(time.Minute)
		os.Exit(0)
	case "child":
		_, _ = os.Stdout.WriteString("started\n")
		time.Sleep(time.Minute)
		os.Exit(0)
	case "told":
		told := make(chan struct{})
		if err := sys.OnTold(func() {}, func() { close(told) }); err != nil {
			os.Exit(4)
		}
		_, _ = os.Stdout.WriteString("started\n")
		select {
		case <-told:
			os.Exit(0)
		case <-time.After(time.Minute):
			os.Exit(5)
		}
	}
	os.Exit(m.Run())
}

// as runs f as the other user of this machine that CI made (GASHO_OTHER_USER, GASHO_OTHER_PASSWORD).
func as(t *testing.T, f func()) {
	t.Helper()
	name, password := os.Getenv("GASHO_OTHER_USER"), os.Getenv("GASHO_OTHER_PASSWORD")
	if name == "" {
		if os.Getenv("CI") != "" {
			t.Fatal("no GASHO_OTHER_USER: CI makes another user for this test")
		}
		t.Skip("no GASHO_OTHER_USER")
	}
	advapi := windows.NewLazySystemDLL("advapi32.dll")
	u, _ := windows.UTF16PtrFromString(name)
	d, _ := windows.UTF16PtrFromString(".")
	p, _ := windows.UTF16PtrFromString(password)
	var token windows.Token
	// LOGON32_LOGON_INTERACTIVE, LOGON32_PROVIDER_DEFAULT.
	ok, _, err := advapi.NewProc("LogonUserW").Call(uintptr(unsafe.Pointer(u)), uintptr(unsafe.Pointer(d)), uintptr(unsafe.Pointer(p)), 2, 0, uintptr(unsafe.Pointer(&token)))
	if ok == 0 {
		t.Fatalf("LogonUser: %v", err)
	}
	defer token.Close()
	runtime.LockOSThread()
	defer runtime.UnlockOSThread()
	if ok, _, err := advapi.NewProc("ImpersonateLoggedOnUser").Call(uintptr(token)); ok == 0 {
		t.Fatalf("ImpersonateLoggedOnUser: %v", err)
	}
	defer windows.RevertToSelf()
	f()
}

// Gasho.Hub#469 5: another user of the machine who reads what holds the registrations is refused, where every user may
// read what is not made so.
func TestAnotherUserIsRefused(t *testing.T) {
	public, err := os.MkdirTemp(os.Getenv("PUBLIC"), "gasho-hub-test-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(public) })
	write := func(path string) string {
		t.Helper()
		if err := os.WriteFile(path, []byte("secret"), 0o644); err != nil {
			t.Fatal(err)
		}
		return path
	}
	open := write(filepath.Join(public, "open"))
	// The folder Gasho makes, with what is made in it later.
	made := filepath.Join(public, "gasho", "hub")
	if err := sys.MkdirAll(made); err != nil {
		t.Fatal(err)
	}
	// One that was there, with a file in it.
	before := filepath.Join(public, "before")
	if err := os.Mkdir(before, 0o755); err != nil {
		t.Fatal(err)
	}
	old := write(filepath.Join(before, "old"))
	if err := sys.OwnDir(before); err != nil {
		t.Fatal(err)
	}
	// A database in a folder that is the user's own to share (GASHO_DB).
	db := filepath.Join(public, "hub.db")
	if err := sys.OwnFiles(db, db+"-wal", db+"-shm"); err != nil {
		t.Fatal(err)
	}
	refused := []string{
		write(filepath.Join(made, "hub.db")), write(filepath.Join(public, "gasho", "hub.env")), old, write(filepath.Join(before, "new")), write(db), write(db + "-wal"),
	}
	planted := filepath.Join(public, "planted")
	as(t, func() {
		if _, err := os.ReadFile(open); err != nil {
			t.Errorf("the other user cannot read what is open to all: %v", err)
		}
		if err := os.WriteFile(planted, nil, 0o644); err != nil {
			t.Errorf("the other user cannot write where all may: %v", err)
		}
		for _, f := range refused {
			if b, err := os.ReadFile(f); !errors.Is(err, fs.ErrPermission) {
				t.Errorf("the other user read %s: %q, %v", f, b, err)
			}
		}
		if _, err := os.ReadDir(made); !errors.Is(err, fs.ErrPermission) {
			t.Errorf("the other user listed %s: %v", made, err)
		}
	})
	// This one reads them still.
	for _, f := range refused {
		if _, err := os.ReadFile(f); err != nil {
			t.Error(err)
		}
	}
	// One that the other user put there first stays that user's to open: nothing of this one's is written in it.
	if err := sys.OwnFiles(planted); err == nil {
		t.Error("a file of the other user is taken for this one's")
	}
}

func startSelf(t *testing.T, what string, start func(*exec.Cmd) error) *exec.Cmd {
	t.Helper()
	c := exec.Command(os.Args[0])
	c.Env = append(os.Environ(), sleepEnv+"="+what)
	out, err := c.StdoutPipe()
	if err != nil {
		t.Fatal(err)
	}
	if err := start(c); err != nil {
		t.Fatal(err)
	}
	b := make([]byte, 7)
	if _, err := out.Read(b); err != nil || string(b) != "started" {
		t.Fatalf("it said %q, %v", b, err)
	}
	return c
}

// A group ends with what its process started.
func TestAGroupEndsWithItsChildren(t *testing.T) {
	var g *sys.Group
	c := startSelf(t, "parent", func(c *exec.Cmd) (err error) {
		g, err = sys.StartGroup(c)
		return err
	})
	done := make(chan error, 1)
	// The child holds the pipe of its output, too: Wait ends once both have.
	go func() { done <- c.Wait() }()
	g.Kill()
	select {
	case <-done:
	case <-time.After(20 * time.Second):
		t.Fatal("the group did not end")
	}
	g.Close()
}

func TestAProcessIsToldToEnd(t *testing.T) {
	c := startSelf(t, "told", (*exec.Cmd).Start)
	if err := sys.TellToEnd(c.Process.Pid); err != nil {
		t.Fatal(err)
	}
	if err := c.Wait(); err != nil {
		t.Errorf("told to end, it ended with %v", err)
	}
	if err := sys.TellToEnd(os.Getpid()); err == nil {
		t.Error("told a process that does not wait for it")
	}
}

// A folder with a program that runs is left whole.
func TestRemoveTreeLeavesAFolderInUse(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "1.0.0")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(os.Args[0])
	if err != nil {
		t.Fatal(err)
	}
	program, other := filepath.Join(dir, "p.exe"), filepath.Join(dir, "a")
	if err := errors.Join(os.WriteFile(program, data, 0o755), os.WriteFile(other, nil, 0o644)); err != nil {
		t.Fatal(err)
	}
	c := exec.Command(program)
	c.Env = append(os.Environ(), sleepEnv+"=child")
	if err := c.Start(); err != nil {
		t.Fatal(err)
	}
	if err := sys.RemoveTree(dir); err == nil {
		t.Error("removed a folder with a program that runs")
	}
	if _, err := os.Stat(other); err != nil {
		t.Errorf("the folder is not whole: %v", err)
	}
	_ = c.Process.Kill()
	_ = c.Wait()
	if err := sys.RemoveTree(dir); err != nil {
		t.Errorf("once it ended: %v", err)
	}
}

// What starts at the sign-in, and the PATH: added once and taken away, and the rest of the PATH stays as it is.
func TestTheUsersPath(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "current")
	has := func() bool {
		path, err := sys.UserPath()
		if err != nil {
			t.Fatal(err)
		}
		for _, d := range strings.Split(path, ";") {
			if strings.EqualFold(d, dir) {
				return true
			}
		}
		return false
	}
	before, err := sys.UserPath()
	if err != nil {
		t.Fatal(err)
	}
	for _, want := range []bool{true, false} {
		if added, err := sys.AddToPath(dir); err != nil || added != want {
			t.Fatalf("AddToPath: %v, %v; want %v", added, err, want)
		}
		if !has() {
			t.Fatal("it is not on the PATH")
		}
	}
	if err := sys.RemoveFromPath(dir); err != nil {
		t.Fatal(err)
	}
	if after, _ := sys.UserPath(); after != before {
		t.Errorf("the PATH is %q, not %q", after, before)
	}
}
