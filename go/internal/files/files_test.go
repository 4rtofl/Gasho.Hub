// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package files

import "testing"

func TestPathsAreDecodedAsDecodeURIComponentDecodesThem(t *testing.T) {
	for in, want := range map[string]string{"/a%20b": "/a b", "/%E3%81%82": "/あ", "/plain": "/plain", "/%2e%2e/x": "/../x", "/%41": "/A"} {
		if got, ok := DecodeURIComponent(in); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", in, got, ok, want)
		}
	}
	for _, in := range []string{"/%", "/%4", "/%zz", "/%E0%A4", "/%FF"} {
		if got, ok := DecodeURIComponent(in); ok {
			t.Errorf("%s: %q, want an error", in, got)
		}
	}
}

func TestTypesOfTheFiles(t *testing.T) {
	for file, want := range map[string]string{
		"index.html": "text/html; charset=utf-8", "a.mjs": "text/javascript; charset=utf-8", "x.map": "application/json",
		"m.webmanifest": "application/manifest+json", "f.woff2": "font/woff2", "noext": "application/octet-stream",
		"a.HTML": "application/octet-stream",
	} {
		if got := MimeOf(file); got != want {
			t.Errorf("%s: %q, want %q", file, got, want)
		}
	}
}
