// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay

import "testing"

// A file inside a session's folder is named from the folder, on Windows too: no drive, and no way out of it.
func TestAPathInsideAFolderIsNoneOfWindowsOwn(t *testing.T) {
	for path, want := range map[string]string{
		"src/a b/あ.txt": "", `C:\a`: "セッションのフォルダーの中のパスを指定してください。", "C:/a": "セッションのフォルダーの中のパスを指定してください。",
		`\\server\share`: "セッションのフォルダーの中のパスを指定してください。",
	} {
		if got := filePathError(path, true); got != want {
			t.Errorf("%s: %q", path, got)
		}
	}
	if got := sessionLabel(map[string]any{"cwd": `C:\Users\rg\作業 フォルダー`}, "s1"); got != "作業 フォルダー" {
		t.Error(got)
	}
}
