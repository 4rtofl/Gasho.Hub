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

// own makes a folder that is its owner's alone, or leaves the one there to its owner alone.
func own(dir string) error {
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	st, err := os.Stat(dir)
	if err != nil || st.Mode().Perm()&0o077 == 0 {
		return err
	}
	return os.Chmod(dir, st.Mode().Perm()&0o700)
}

// isOwn says whether a file of a folder left to its owner alone (own) is so too: nobody else comes to it.
func isOwn(string) bool { return true }

// asItIs has an open fail for a link, and not wait for the other end of a named pipe.
const asItIs = syscall.O_NOFOLLOW | syscall.O_NONBLOCK

func openShared(path string) (*os.File, error) { return os.OpenFile(path, os.O_RDONLY|asItIs, 0) }

func rename(from, to string) error { return os.Rename(from, to) }

// inUse: a file that a program has open can be renamed and removed all the same.
func inUse(error) bool { return false }
