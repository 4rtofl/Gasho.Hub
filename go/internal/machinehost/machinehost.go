// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package machinehost tells which machine gasho-hub runs on, as the screens are told it (MachineHost): a mark that is
// the same for the gasho-daemon and the gasho-senju of the machine, and the kind of its OS (4rtofl/Gasho.Epic#2165).
//
// The mark is random, kept in one file that all of them read, and made by the first that finds none. Nothing of the
// machine can be read from it. gasho-daemon and gasho-senju do the same with the crate gasho-machine (Gasho.Daemon's
// machine/): what changes here changes there.
package machinehost

import (
	"crypto/rand"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"unicode"
)

const (
	// tries is how many times Mark looks again after another program was there first, or after it replaced what is no mark.
	tries = 5
	// MaxOSName is how long the name of an OS is at most.
	MaxOSName = 60
)

// Host is this machine, with the mark in File.
func Host() map[string]any { return Of(File()) }

// Of is this machine, with the mark in file ("": none). Without one when it can be neither read nor made.
func Of(file string) map[string]any {
	host := map[string]any{}
	if file != "" {
		if mark, err := Mark(file); err == nil {
			host["mark"] = mark
		}
	}
	switch runtime.GOOS {
	case "darwin":
		host["os"] = "macos"
	case "linux", "windows":
		host["os"] = runtime.GOOS
	}
	if name := osName(); name != "" {
		host["osName"] = name
	}
	return host
}

// File is where the mark is: ~/.local/share/gasho/machine-mark, on Windows %LOCALAPPDATA%\gasho\machine-mark; "" without
// a home folder.
func File() string { return FileIn(os.Getenv) }

// FileIn is File with the environment variables of getenv. XDG_DATA_HOME is not followed: a program of the desktop and
// a service may have different ones, and would have different marks.
func FileIn(getenv func(string) string) string {
	if runtime.GOOS == "windows" {
		if local := getenv("LOCALAPPDATA"); local != "" {
			return filepath.Join(local, "gasho", "machine-mark")
		}
		return ""
	}
	if home := getenv("HOME"); home != "" {
		return filepath.Join(home, ".local", "share", "gasho", "machine-mark")
	}
	return ""
}

// IsMark is ^[0-9a-f]{32}$.
func IsMark(s string) bool {
	if len(s) != 32 {
		return false
	}
	for _, c := range []byte(s) {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Mark is the mark in file, made when there is none, and made again when what is there is no mark.
func Mark(file string) (string, error) {
	for range tries {
		text, err := os.ReadFile(file)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		if mark := strings.TrimRight(string(text), "\r\n"); err == nil && IsMark(mark) {
			return mark, nil
		}
		// Read again after it is put there: another program may have been first.
		if err := put(file, err == nil); err != nil {
			return "", err
		}
	}
	return "", errors.New("the mark of the machine keeps changing")
}

// put puts a new mark at file, whole at once: only when there is none, or in place of one that is broken.
func put(file string, broken bool) error {
	dir := filepath.Dir(file)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return err
	}
	bytes := make([]byte, 16)
	_, _ = rand.Read(bytes)                               // It never fails (crypto/rand).
	tmp, err := os.CreateTemp(dir, ".machine-mark.*.tmp") // Of mode 0600.
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	_, err = tmp.WriteString(hex.EncodeToString(bytes) + "\n")
	err = errors.Join(err, tmp.Sync(), tmp.Close())
	if err != nil {
		return err
	}
	if broken {
		return os.Rename(tmp.Name(), file)
	}
	// Another program was first: its mark is the machine's.
	if err := os.Link(tmp.Name(), file); !errors.Is(err, fs.ErrExist) {
		return err
	}
	return nil
}

// osName is what the OS is called, where its kind says too little: the distribution of a Linux.
func osName() string {
	if runtime.GOOS != "linux" {
		return ""
	}
	text, err := os.ReadFile("/etc/os-release")
	if err != nil {
		text, _ = os.ReadFile("/usr/lib/os-release")
	}
	return osNameIn(string(text))
}

// osNameIn is NAME of an os-release(5).
func osNameIn(osRelease string) string {
	for line := range strings.Lines(osRelease) {
		value, ok := strings.CutPrefix(line, "NAME=")
		if !ok {
			continue
		}
		value = strings.TrimSpace(value)
		for _, q := range []string{`"`, "'"} {
			if len(value) > 1 && strings.HasPrefix(value, q) && strings.HasSuffix(value, q) {
				value = value[1 : len(value)-1]
				break
			}
		}
		name := []rune(strings.Map(func(r rune) rune {
			if unicode.IsControl(r) {
				return -1
			}
			return r
		}, value))
		return string(name[:min(len(name), MaxOSName)])
	}
	return ""
}
