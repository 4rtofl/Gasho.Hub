// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package machinepath reads the paths of a working server, whose system is not this machine's: macOS's and Linux's
// (/home/…), and Windows's (C:\…, \\server\…: 4rtofl/Gasho.Epic#1565). Each path says which it is by how it begins.
package machinepath

import "strings"

// onWindows says whether p is a whole path of Windows: a drive's (C:\ or C:/) or of a share (\\server\share).
func onWindows(p string) bool {
	if strings.HasPrefix(p, `\\`) {
		return true
	}
	return len(p) >= 3 && ('a' <= p[0]|0x20 && p[0]|0x20 <= 'z') && p[1] == ':' && (p[2] == '\\' || p[2] == '/')
}

// IsAbs says whether p is a whole path of some system.
func IsAbs(p string) bool { return strings.HasPrefix(p, "/") || onWindows(p) }

// OnWindows says whether p is a whole path of Windows.
func OnWindows(p string) bool { return onWindows(p) }

// Join is the path of name in the folder parent, a whole path of Windows: with the separator that parent has.
func Join(parent, name string) string {
	if strings.HasSuffix(parent, `\`) || strings.HasSuffix(parent, "/") {
		return parent + name
	}
	if strings.Contains(parent, "/") && !strings.Contains(parent, `\`) {
		return parent + "/" + name
	}
	return parent + `\` + name
}

// Base is the last name of p; "" for the root of macOS and Linux.
func Base(p string) string {
	separators := "/"
	if onWindows(p) {
		separators = `/\`
	}
	p = strings.TrimRight(p, separators)
	return p[strings.LastIndexAny(p, separators)+1:]
}

// Inside says whether path is dir or in it. Windows does not tell capitals from small letters, and takes / for \.
func Inside(dir, path string) bool {
	if onWindows(dir) && onWindows(path) {
		same := func(p string) string { return strings.ToLower(strings.ReplaceAll(p, "/", `\`)) }
		dir, path = strings.TrimRight(same(dir), `\`), strings.TrimRight(same(path), `\`)
		return path == dir || strings.HasPrefix(path, dir+`\`)
	}
	return path == dir || strings.HasPrefix(path, dir+"/")
}
