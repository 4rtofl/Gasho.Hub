// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package media

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
)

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
		// apps/hub/test/media.test.ts:194 (4rtofl/Gasho.Legacy 3cbef57): one range, several or one it does not understand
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
		if got, _ := queryParam(q, "path"); got != want {
			t.Errorf("queryParam(%q, path) = %q, want %q", q, got, want)
		}
	}
	if got := encodeURIComponent("a b(1)!.svg"); got != "a%20b(1)!.svg" {
		t.Error(got)
	}
	if got := encodeURIComponent("画.png"); got != "%E7%94%BB.png" {
		t.Error(got)
	}
}

// fakeFile is a file on a working server, read as media.get reads it.
func fakeFile(mime string, data []byte) Read {
	return func(_, _, _ string, offset, length int64) relay.MediaAnswer {
		size := int64(len(data))
		return relay.MediaAnswer{Mime: mime, Size: size, Mtime: 1_700_000_000_000, Offset: offset,
			Bytes: data[min(offset, size):min(offset+length, size)]}
	}
}

// get asks /media/m/s for file (and download), with the request's headers.
func get(read Read, file string, download string, headers ...string) *httptest.ResponseRecorder {
	q := url.Values{"path": {file}}
	if download != "" {
		q.Set("download", download)
	}
	r := httptest.NewRequest(http.MethodGet, "/media/m/s?"+q.Encode(), nil)
	for i := 0; i+1 < len(headers); i += 2 {
		r.Header.Set(headers[i], headers[i+1])
	}
	w := httptest.NewRecorder()
	(&Media{Read: read}).serve(w, r, r.URL.EscapedPath())
	return w
}

// An image or a video is shown in the browser; with download=1 it is saved. Any other file (the working server gives
// application/octet-stream for it, or a type of its own) is always saved, its name in filename*, and its bytes are the
// file's, across parts of media.get (4rtofl/Gasho.Epic#73).
func TestDispositionIsInlineOnlyForImagesAndVideosNotToBeDownloaded(t *testing.T) {
	big := bytes.Repeat([]byte("0123456789abcdef"), relay.MaxMediaPart/16*2+3)
	for _, c := range []struct {
		file, mime, download string
		data                 []byte
		want                 string
	}{
		{"/tmp/a.png", "image/png", "", []byte("png"), "inline; filename*=UTF-8''a.png"},
		{"/tmp/v.mp4", "video/mp4", "", []byte("mp4"), "inline; filename*=UTF-8''v.mp4"},
		{"/tmp/a.png", "image/png", "1", []byte("png"), "attachment; filename*=UTF-8''a.png"},
		{"/tmp/v.mp4", "video/mp4", "1", []byte("mp4"), "attachment; filename*=UTF-8''v.mp4"},
		{"/tmp/写真 1.png", "image/png", "1", []byte("png"), "attachment; filename*=UTF-8''%E5%86%99%E7%9C%9F%201.png"},
		{"/tmp/a.png", "image/png", "0", []byte("png"), "inline; filename*=UTF-8''a.png"},
		{"/tmp/資料 一覧.zip", "application/octet-stream", "", big, "attachment; filename*=UTF-8''%E8%B3%87%E6%96%99%20%E4%B8%80%E8%A6%A7.zip"},
		{"/tmp/report.pdf", "application/octet-stream", "", []byte("%PDF-1.7"), "attachment; filename*=UTF-8''report.pdf"},
		{"/tmp/a b.csv", "application/octet-stream", "", []byte("a,b\n1,2\n"), "attachment; filename*=UTF-8''a%20b.csv"},
		// A working server that still gives a type of its own: HTML is saved, not run.
		{"/tmp/x.html", "text/html", "", []byte("<script>alert(1)</script>"), "attachment; filename*=UTF-8''x.html"},
		{"/tmp/x.html", "application/octet-stream", "1", []byte("<p>"), "attachment; filename*=UTF-8''x.html"},
	} {
		w := get(fakeFile(c.mime, c.data), c.file, c.download)
		h := w.Header()
		// Asked to be saved, any file is untyped: WebKit saves an image or a video only then (4rtofl/Gasho.Web#59).
		mime := c.mime
		if c.download != "" && c.download != "0" {
			mime = "application/octet-stream"
		}
		if w.Code != http.StatusOK || h.Get("Content-Disposition") != c.want || h.Get("Content-Type") != mime ||
			h.Get("X-Content-Type-Options") != "nosniff" || !bytes.Equal(w.Body.Bytes(), c.data) {
			t.Errorf("%s (download=%q): %d %v, %d bytes", c.file, c.download, w.Code, h, w.Body.Len())
		}
		csp := h.Get("Content-Security-Policy")
		if attachment := strings.HasPrefix(c.want, "attachment"); attachment != (csp == "default-src 'none'; sandbox") {
			t.Errorf("%s (download=%q): Content-Security-Policy %q", c.file, c.download, csp)
		}
	}
	// An SVG keeps its own policy, shown or saved.
	for _, download := range []string{"", "1"} {
		h := get(fakeFile("image/svg+xml", []byte("<svg/>")), "/tmp/a.svg", download).Header()
		if h.Get("Content-Security-Policy") != "default-src 'none'; style-src 'unsafe-inline'; sandbox" {
			t.Errorf("svg (download=%q): %v", download, h)
		}
	}
}

// A file to be saved is read by Range, If-Range and ETag as an image or a video is.
func TestADownloadAnswersRangesAsBefore(t *testing.T) {
	data := []byte("0123456789")
	read := fakeFile("application/octet-stream", data)
	w := get(read, "/tmp/a.zip", "", "Range", "bytes=2-4")
	etag := w.Header().Get("ETag")
	if w.Code != http.StatusPartialContent || w.Body.String() != "234" || w.Header().Get("Content-Range") != "bytes 2-4/10" ||
		!strings.HasPrefix(w.Header().Get("Content-Disposition"), "attachment;") || etag == "" {
		t.Fatalf("range: %d %v %q", w.Code, w.Header(), w.Body.String())
	}
	if w := get(read, "/tmp/a.zip", "1", "Range", "bytes=8-", "If-Range", etag); w.Code != http.StatusPartialContent || w.Body.String() != "89" {
		t.Errorf("if-range: %d %q", w.Code, w.Body.String())
	}
	if w := get(read, "/tmp/a.zip", "1", "Range", "bytes=8-", "If-Range", `"other"`); w.Code != http.StatusOK || w.Body.String() != "0123456789" {
		t.Errorf("if-range of another version: %d %q", w.Code, w.Body.String())
	}
	if w := get(read, "/tmp/a.zip", "", "If-None-Match", etag); w.Code != http.StatusNotModified || w.Body.Len() != 0 {
		t.Errorf("if-none-match: %d", w.Code)
	}
	if w := get(read, "/tmp/a.zip", "", "Range", "bytes=10-"); w.Code != http.StatusRequestedRangeNotSatisfiable {
		t.Errorf("unsatisfiable: %d", w.Code)
	}
}
