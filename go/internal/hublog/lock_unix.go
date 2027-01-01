// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build unix

package hublog

import (
	"errors"
	"os"
	"syscall"
)

// lockFile locks a file with flock, which ends as the file is closed. Programs gasho-hub starts do not have the file
// (Go opens it close-on-exec).
func lockFile(f *os.File) lockState {
	for {
		err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB)
		switch {
		case err == nil:
			return lockTaken
		case errors.Is(err, syscall.EINTR):
		case errors.Is(err, syscall.EWOULDBLOCK):
			return lockBusy
		default:
			return lockUnsupported
		}
	}
}

// removeLocked removes a file held locked.
func removeLocked(_ *os.File, path string) error { return os.Remove(path) }

// narrow leaves a folder to its owner alone.
func narrow(dir string) error {
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm()&0o077 == 0 {
		return err
	}
	return os.Chmod(dir, st.Mode().Perm()&0o700)
}
