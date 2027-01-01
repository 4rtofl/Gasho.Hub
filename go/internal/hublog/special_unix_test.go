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
