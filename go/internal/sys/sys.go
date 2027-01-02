// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package sys is what differs between Windows and the other systems (4rtofl/Gasho.Epic#1565), behind one set of
// functions: where a user's files go, links to folders, who may read a file, how a process is ended with its children,
// and the errors of the system. On macOS and Linux they are the calls gasho-hub made before; on Windows they are as
// gasho-daemon has them (Gasho.Daemon's os/src/windows).
package sys

import (
	"errors"
	"os"
	"path/filepath"
)

// DataDir is where the files of this user's programs go: ~/.local/share, or %LOCALAPPDATA% on Windows.
func DataDir(getenv func(string) string) string { return dataDir(getenv) }

// CacheDir is where what can be made again goes: ~/.cache, or %LOCALAPPDATA% on Windows.
func CacheDir(getenv func(string) string) string { return cacheDir(getenv) }

// Home is this user's folder: HOME, or USERPROFILE on Windows.
func Home(getenv func(string) string) string { return getenv(homeEnv) }

// RealPath is path as an absolute path through no link (on Windows, no junction either).
func RealPath(path string) (string, error) { return realPath(path) }

// IsLink says whether path is a link to a folder or a file (on Windows, a junction too).
func IsLink(path string) bool {
	st, err := os.Lstat(path)
	return err == nil && isLink(path, st)
}

// SetLink makes link lead to the folder target (relative to the link's folder, or absolute), in place of where it led.
func SetLink(target, link string) error { return setLink(target, link) }

// Rename is os.Rename. On Windows, where a file or a folder that a program reads at the moment cannot be renamed or
// replaced, it is tried again for a while.
func Rename(from, to string) error { return rename(from, to) }

// Executable says whether a file may be run (fs.accessSync(file, X_OK) of Node.js).
func Executable(file string) bool {
	st, err := os.Stat(file)
	return err == nil && st.Mode().IsRegular() && executable(file)
}

// NobodyReads says whether err, of writing to a pipe, is that what read it is gone.
func NobodyReads(err error) bool { return nobodyReads(err) }

// AddrInUse says whether err, of listening on a port, is that another program has it.
func AddrInUse(err error) bool { return addrInUse(err) }

// MkdirAll is os.MkdirAll(dir, 0o755). On Windows, the folders it makes are this user's alone (and the system's), with
// what is made in them.
func MkdirAll(dir string) error { return mkdirAll(dir) }

// OwnDir makes dir, a folder of Gasho's alone. On Windows, one that is there is made this user's alone too; elsewhere it
// is left as it is.
func OwnDir(dir string) error { return ownDir(dir) }

// OwnFiles has the files be this user's alone on Windows, where their folder lets in others (one the user chose:
// GASHO_DB, GASHO_HUB_HOME); one that is not there is made, empty, so that what opens it writes in one of this user's,
// and one of another user is refused. Elsewhere it does nothing.
func OwnFiles(files ...string) error { return ownFiles(files) }

// RemoveTree is os.RemoveAll. On Windows, where a file in use cannot be removed, a folder that has one is left whole.
func RemoveTree(path string) error { return removeTree(path) }

// ErrHeld is of a file that another process holds (Hold).
var ErrHeld = errors.New("another process holds the file")

// Hold opens file (made when it is not there) to be this process's until it is closed, or the process ends, however it
// does: ErrHeld when another has it. What is in it can be read meanwhile.
func Hold(file string) (*os.File, error) { return hold(file) }

// Held says whether a process holds file (Hold).
func Held(file string) bool { return held(file) }

// absoluteFrom is target as it is, or from the folder of link when it is relative.
func absoluteFrom(link, target string) (string, error) {
	if !filepath.IsAbs(target) {
		target = filepath.Join(filepath.Dir(link), target)
	}
	return filepath.Abs(target)
}
