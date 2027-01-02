// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package machinepath_test

import (
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/machinepath"
)

// Gasho.Epic#1565: a folder of a working server on Windows, with a space and Japanese in its name.
const win = `C:\Users\rg\作業 フォルダー`

func TestIsAbs(t *testing.T) {
	for path, want := range map[string]bool{
		"/home/rg": true, "/": true, win: true, `c:/repos`: true, `C:\`: true, `\\server\share\a`: true,
		"": false, "a/b": false, `a\b`: false, "C:": false, "C:a": false, `\a`: false, "~/a": false, `1:\a`: false, "あ:/a": false,
	} {
		if got := machinepath.IsAbs(path); got != want {
			t.Errorf("IsAbs(%q) = %v", path, got)
		}
	}
}

func TestJoinAndBase(t *testing.T) {
	for _, c := range [][3]string{
		{win, "新しい", win + `\新しい`}, {`C:\`, "a", `C:\a`}, {"C:/repos/", "a", "C:/repos/a"}, {`\\server\share`, "a", `\\server\share\a`},
	} {
		if got := machinepath.Join(c[0], c[1]); got != c[2] {
			t.Errorf("Join(%q, %q) = %q, want %q", c[0], c[1], got, c[2])
		}
	}
	for path, want := range map[string]string{
		win: "作業 フォルダー", win + `\`: "作業 フォルダー", "C:/repos/a": "a", `C:\`: `C:`, "/home/rg/": "rg", "/": "", "/home/a\\b": "a\\b",
	} {
		if got := machinepath.Base(path); got != want {
			t.Errorf("Base(%q) = %q, want %q", path, got, want)
		}
	}
}

func TestInside(t *testing.T) {
	for _, c := range []struct {
		dir, path string
		want      bool
	}{
		{"/w/a", "/w/a", true}, {"/w/a", "/w/a/b", true}, {"/w/a", "/w/ab", false}, {"/w/a", "/W/A/b", false},
		{win, win, true}, {win, win + `\src`, true}, {win, win + "/src", true}, {win, win + "2", false}, {`C:\a`, `c:\A\b`, true},
	} {
		if got := machinepath.Inside(c.dir, c.path); got != c.want {
			t.Errorf("Inside(%q, %q) = %v", c.dir, c.path, got)
		}
	}
}
