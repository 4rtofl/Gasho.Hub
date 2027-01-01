// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package sys

import (
	"errors"
	"strings"
	"unsafe"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"
)

// The PATH of this user alone (HKCU\Environment), which Windows puts after the machine's. It is read and written as it
// stands there, with the names of variables in it (%USERPROFILE%\…).
const pathValue = "Path"

func environment(access uint32) (registry.Key, error) {
	return registry.OpenKey(registry.CURRENT_USER, "Environment", access)
}

// UserPath is the PATH of this user alone; "" when there is none.
func UserPath() (string, error) {
	k, err := environment(registry.QUERY_VALUE)
	if err != nil {
		return "", err
	}
	defer k.Close()
	path, _, err := k.GetStringValue(pathValue)
	if errors.Is(err, registry.ErrNotExist) {
		return "", nil
	}
	return path, err
}

func sameDir(a, b string) bool {
	clean := func(d string) string { return strings.TrimRight(strings.Trim(strings.TrimSpace(d), `"`), `\/`) }
	return strings.EqualFold(clean(a), clean(b))
}

// AddToPath puts dir at the end of this user's PATH, and says whether it was not there. Programs started from now on
// have it.
func AddToPath(dir string) (added bool, err error) {
	path, err := UserPath()
	if err != nil {
		return false, err
	}
	for _, d := range strings.Split(path, ";") {
		if sameDir(d, dir) {
			return false, nil
		}
	}
	// A ; at the end stays there, for RemoveFromPath to leave it as it was.
	switch {
	case strings.HasSuffix(path, ";"):
		dir += ";"
	case path != "":
		dir = ";" + dir
	}
	return true, setUserPath(path + dir)
}

// RemoveFromPath takes dir from this user's PATH, and leaves the rest as it is.
func RemoveFromPath(dir string) error {
	path, err := UserPath()
	if err != nil {
		return err
	}
	var left []string
	for _, d := range strings.Split(path, ";") {
		if !sameDir(d, dir) {
			left = append(left, d)
		}
	}
	now := strings.Join(left, ";")
	if now == path {
		return nil
	}
	return setUserPath(now)
}

func setUserPath(path string) error {
	k, err := environment(registry.QUERY_VALUE | registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	_, kind, err := k.GetStringValue(pathValue)
	switch {
	case path == "":
		err = k.DeleteValue(pathValue)
	case err == nil && kind == registry.SZ:
		err = k.SetStringValue(pathValue, path)
	default:
		err = k.SetExpandStringValue(pathValue, path)
	}
	if err == nil {
		sayEnvironmentChanged()
	}
	return err
}

// sayEnvironmentChanged has Explorer read the environment again, which the programs it starts from now on get
// (WM_SETTINGCHANGE, to every window; one that does not answer is not waited for).
func sayEnvironmentChanged() {
	const (
		broadcast     = 0xffff
		settingChange = 0x001a
		abortIfHung   = 0x0002
	)
	what, err := windows.UTF16PtrFromString("Environment")
	if err != nil {
		return
	}
	var result uintptr
	_, _, _ = windows.NewLazySystemDLL("user32.dll").NewProc("SendMessageTimeoutW").Call(
		broadcast, settingChange, 0, uintptr(unsafe.Pointer(what)), abortIfHung, 1000, uintptr(unsafe.Pointer(&result)))
}
