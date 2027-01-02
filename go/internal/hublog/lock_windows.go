// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"time"

	"golang.org/x/sys/windows"

	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// lockFile locks one byte far past the end of a file (at 2^62), as a lock of Windows keeps others from reading what is
// locked. It ends as the file is closed.
func lockFile(f *os.File) lockState {
	at := windows.Overlapped{OffsetHigh: 1 << 30}
	err := windows.LockFileEx(windows.Handle(f.Fd()), windows.LOCKFILE_EXCLUSIVE_LOCK|windows.LOCKFILE_FAIL_IMMEDIATELY, 0, 1, 0, &at)
	switch {
	case err == nil:
		return lockTaken
	case errors.Is(err, windows.ERROR_LOCK_VIOLATION), errors.Is(err, windows.ERROR_IO_PENDING):
		return lockBusy
	}
	return lockUnsupported
}

// removeLocked removes a file held locked. Windows removes no file that is open, so it is closed first; should another
// process take it in between, it is not removed, and is compressed again once that one ends.
func removeLocked(f *os.File, path string) error {
	_ = f.Close()
	return os.Remove(path)
}

// own makes a folder that is this user's alone (and the system's), with those above it that are not there. One that is
// there is left as it is, as other things may be in it: where it lets in others than this user, the system and the
// administrators, who can take any file all the same, it is refused.
func own(dir string) error {
	if err := sys.MkdirAll(dir); err != nil {
		return err
	}
	who, err := sys.Others(dir)
	if err != nil || who == "" {
		return err
	}
	return fmt.Errorf("%s is open to %s, and was left as it is; give GASHO_HUB_RUNLOG a folder that is not there yet, or let only yourself, SYSTEM and Administrators into this one", dir, who)
}

// isOwn says whether a file lets in nobody that its folder may not (own): it may by itself, whatever its folder does.
func isOwn(path string) bool {
	who, err := sys.Others(path)
	return err == nil && who == ""
}

// asItIs is of Unix: the folder is its owner's and SYSTEM's alone here (own), and has no named pipes.
const asItIs = 0

// openShared opens a file to read it, and lets others remove it meanwhile, which os.Open does not.
func openShared(path string) (*os.File, error) {
	name, err := windows.UTF16PtrFromString(path)
	if err != nil {
		return nil, err
	}
	h, err := windows.CreateFile(name, windows.GENERIC_READ, windows.FILE_SHARE_READ|windows.FILE_SHARE_WRITE|windows.FILE_SHARE_DELETE, nil,
		windows.OPEN_EXISTING, windows.FILE_ATTRIBUTE_NORMAL, 0)
	if err != nil {
		return nil, &fs.PathError{Op: "open", Path: path, Err: err}
	}
	return os.NewFile(uintptr(h), path), nil
}

// renameFor is how long a rename is tried for: an antivirus looks at a new file for a moment. It is well below numberWait,
// as others wait meanwhile (numbering).
const renameFor = 300 * time.Millisecond

func rename(from, to string) error {
	for until := time.Now().Add(renameFor); ; time.Sleep(20 * time.Millisecond) {
		err := os.Rename(from, to)
		if err == nil || !inUse(err) && !errors.Is(err, windows.ERROR_ACCESS_DENIED) || !time.Now().Before(until) {
			return err
		}
	}
}

// inUse says whether err is that a program has the file open, and lets nobody remove it.
func inUse(err error) bool { return errors.Is(err, windows.ERROR_SHARING_VIOLATION) }
