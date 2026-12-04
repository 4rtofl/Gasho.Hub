package media

import "testing"

func TestByteRange(t *testing.T) {
	type r struct {
		kind       rangeKind
		start, end int64
	}
	for _, c := range []struct {
		header string
		size   int64
		want   r
	}{
		// apps/hub/test/media.test.ts:194 (4rtofl/Gasho 3cbef57): one range, several or one it does not understand
		// mean the whole file.
		{"bytes=0-499", 1000, r{part, 0, 499}},
		{"bytes=500-", 1000, r{part, 500, 999}},
		{"bytes=900-2000", 1000, r{part, 900, 999}},
		{"bytes=-100", 1000, r{part, 900, 999}},
		{"bytes=-2000", 1000, r{part, 0, 999}},
		{"bytes=1000-", 1000, r{unsatisfiable, 0, 0}},
		{"bytes=-0", 1000, r{unsatisfiable, 0, 0}},
		{"bytes=0-", 0, r{unsatisfiable, 0, 0}},
		{"bytes=0-1,5-6", 1000, r{whole, 0, 0}},
		{"bytes=5-1", 1000, r{whole, 0, 0}},
		{"items=0-1", 1000, r{whole, 0, 0}},
		{"bytes=-", 1000, r{whole, 0, 0}},
		// src/media.rs of the Rust gasho-hub.
		{" Bytes = 2 - 4 ", 10, r{part, 2, 4}},
		{"bytes=99999999999999999999-", 10, r{whole, 0, 0}},
	} {
		kind, start, end := byteRange(c.header, c.size)
		if got := (r{kind, start, end}); got != c.want {
			t.Errorf("byteRange(%q, %d) = %v, want %v", c.header, c.size, got, c.want)
		}
	}
}

func TestJavaScriptForms(t *testing.T) {
	if got := utcString(0); got != "Thu, 01 Jan 1970 00:00:00 GMT" {
		t.Error(got)
	}
	if got := utcString(9_000_000_000_000_000); got != "Invalid Date" {
		t.Error(got)
	}
	if !matches([]string{`W/"a", "b"`}, `"a"`) || matches([]string{`"b"`}, `"a"`) || !matches([]string{"*"}, `"a"`) {
		t.Error("matches")
	}
	for q, want := range map[string]string{
		"x=1&path=%2Fa%20b+c.png": "/a b c.png",
		"path=%2Fa%zz":            "/a%zz",
		"path=%FF":                "�",
		"x=1":                     "",
	} {
		if got := queryPath(q); got != want {
			t.Errorf("queryPath(%q) = %q, want %q", q, got, want)
		}
	}
	if got := encodeURIComponent("a b(1)!.svg"); got != "a%20b(1)!.svg" {
		t.Error(got)
	}
	if got := encodeURIComponent("画.png"); got != "%E7%94%BB.png" {
		t.Error(got)
	}
}
