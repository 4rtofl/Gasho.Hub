// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"errors"
	"os"

	"golang.org/x/sys/windows"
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

// narrow: a folder of %LOCALAPPDATA% is its owner's alone already.
func narrow(string) error { return nil }
