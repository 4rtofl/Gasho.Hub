// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package sys

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"syscall"
)

// Exe is what the file of a program ends with.
const Exe = ""

const homeEnv = "HOME"

func dataDir(getenv func(string) string) string {
	return filepath.Join(getenv(homeEnv), ".local", "share")
}

func cacheDir(getenv func(string) string) string { return filepath.Join(getenv(homeEnv), ".cache") }

func nobodyReads(err error) bool { return errors.Is(err, syscall.EPIPE) }

func realPath(path string) (string, error) { return filepath.EvalSymlinks(path) }

func isLink(_ string, st fs.FileInfo) bool { return st.Mode()&fs.ModeSymlink != 0 }

// setLink makes the link aside and renames it over the one before, so that there is one at every moment.
func setLink(target, link string) error {
	tmp := fmt.Sprintf("%s.%d", link, os.Getpid())
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return err
	}
	return os.Rename(tmp, link)
}

func rename(from, to string) error { return os.Rename(from, to) }

func executable(file string) bool { return syscall.Access(file, 1) == nil } // X_OK

func addrInUse(err error) bool { return errors.Is(err, syscall.EADDRINUSE) }

func mkdirAll(dir string) error { return os.MkdirAll(dir, 0o755) }

func ownDir(dir string) error { return os.MkdirAll(dir, 0o755) }

func ownFiles([]string) error { return nil }

func removeTree(path string) error { return os.RemoveAll(path) }

func hold(file string) (*os.File, error) {
	f, err := os.OpenFile(file, os.O_RDWR|os.O_CREATE, 0o644)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX|syscall.LOCK_NB); err != nil {
		f.Close()
		if errors.Is(err, syscall.EWOULDBLOCK) {
			return nil, ErrHeld
		}
		return nil, err
	}
	return f, nil
}

func held(file string) bool {
	f, err := os.Open(file)
	if err != nil {
		return false
	}
	defer f.Close()
	return errors.Is(syscall.Flock(int(f.Fd()), syscall.LOCK_SH|syscall.LOCK_NB), syscall.EWOULDBLOCK)
}

// Errno is the error of the system in err; ok is false when it has none.
func Errno(err error) (errno syscall.Errno, ok bool) {
	ok = errors.As(err, &errno)
	return errno, ok
}

// OnTold calls end when another process tells this one to end (TellToEnd). On macOS and Linux that is a signal
// (SIGTERM), which the caller takes: nothing is done.
func OnTold(_, _ func()) error { return nil }

// TellToEnd tells the process pid to end.
func TellToEnd(pid int) error { return syscall.Kill(pid, syscall.SIGTERM) }
