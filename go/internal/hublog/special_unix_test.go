// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package hublog

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"
	"time"
)

// What has the name of a file of the log and is none is not opened: a link leads anywhere, and a FIFO would be waited for.
func TestOnlyPlainFilesAreOpened(t *testing.T) {
	dir, elsewhere := t.TempDir(), t.TempDir()
	put(t, elsewhere, "a", []byte(lineOf("elsewhere")))
	link := func(name string) {
		if err := os.Symlink(filepath.Join(elsewhere, "a"), filepath.Join(dir, name)); err != nil {
			t.Fatal(err)
		}
	}
	fifo := func(name string) {
		if err := syscall.Mkfifo(filepath.Join(dir, name), 0o600); err != nil {
			t.Fatal(err)
		}
	}
	// Beside the compressed one, which is read.
	link("20270101-000.jsonl")
	put(t, dir, "20270101-000.jsonl.gz", zipped(lineOf("a")))
	fifo("20270101-001.jsonl")
	put(t, dir, "20270101-001.jsonl.gz", zipped(lineOf("b")))
	link("20270101-002.jsonl")
	fifo("20270101-003.jsonl.gz")
	done := make(chan struct{})
	go func() {
		defer close(done)
		page, err := NewReader(dir).Page(Query{})
		if err != nil || page.Skipped != 0 || page.Next != nil {
			t.Errorf("%+v %v", page, err)
		}
		same(t, "texts", pageTexts(page), []string{"b", "a"})
		f := openAt(t, dir, newClock("2027-01-01T12:00:00Z"), Limits{})
		f.Write(LevelInfo, "x", "c")
		if r := sweep(t, f); r != (SweepReport{}) {
			t.Errorf("%+v", r)
		}
	}()
	select {
	case <-done:
	case <-time.After(10 * time.Second):
		t.Fatal("it waits for a FIFO")
	}
	if got := string(content(t, filepath.Join(elsewhere, "a"))); got != lineOf("elsewhere") {
		t.Errorf("elsewhere: %q", got)
	}
}

// What takes a file's place after it was looked at is not followed or waited for either, nor read.
func TestWhatTakesAFilesPlaceAsItIsOpenedIsNotRead(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "20270102-000.jsonl")
	elsewhere := filepath.Join(t.TempDir(), "elsewhere")
	if err := os.WriteFile(elsewhere, []byte("elsewhere"), 0o600); err != nil {
		t.Fatal(err)
	}
	within := func(what string, f func()) {
		t.Helper()
		done := make(chan struct{})
		go func() {
			defer close(done)
			f()
		}()
		select {
		case <-done:
		case <-time.After(10 * time.Second):
			t.Fatalf("%s is waited for", what)
		}
	}
	// As it is once openPlain has looked at it.
	if err := os.Symlink(elsewhere, path); err != nil {
		t.Fatal(err)
	}
	if f, err := openShared(path); err == nil {
		_ = f.Close()
		t.Error("a link is followed")
	}
	_ = os.Remove(path)
	if err := syscall.Mkfifo(path, 0o600); err != nil {
		t.Fatal(err)
	}
	within("a named pipe", func() {
		if f, err := openShared(path); err == nil {
			_ = f.Close()
		}
	})

	// And as they change places all the while.
	stop, stopped := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(stopped)
		next := filepath.Join(dir, "next")
		for i := 0; ; i++ {
			select {
			case <-stop:
				return
			default:
			}
			switch i % 3 {
			case 0:
				_ = os.WriteFile(next, []byte("the log's"), 0o600)
			case 1:
				_ = os.Symlink(elsewhere, next)
			case 2:
				_ = syscall.Mkfifo(next, 0o600)
			}
			_ = os.Rename(next, path)
		}
	}()
	defer func() {
		close(stop)
		<-stopped
	}()
	for _, flag := range []int{os.O_RDONLY, os.O_RDWR | os.O_APPEND} {
		within("what took the place", func() {
			for until := time.Now().Add(500 * time.Millisecond); time.Now().Before(until); {
				f, err := openPlain(path, flag)
				if err != nil {
					continue
				}
				st, err := f.Stat()
				other, _ := os.Stat(elsewhere)
				if err != nil || !st.Mode().IsRegular() || os.SameFile(st, other) {
					t.Errorf("opened: %v %v", st, err)
				}
				_ = f.Close()
			}
		})
	}
}
