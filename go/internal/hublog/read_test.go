// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func pageTexts(p Page) []string {
	out := []string{}
	for _, l := range p.Lines {
		out = append(out, l.Text)
	}
	return out
}

// readAll is every line q finds, newest first, page by page.
func readAll(t *testing.T, r *Reader, q Query) []string {
	t.Helper()
	out := []string{}
	for range 10000 {
		page, err := r.Page(q)
		if err != nil {
			t.Fatal(err)
		}
		out = append(out, pageTexts(page)...)
		if page.Next == nil {
			return out
		}
		if q.Before != nil && !page.Next.before(*q.Before) {
			t.Fatalf("%v does not go back from %v", page.Next, q.Before)
		}
		q.Before = page.Next
	}
	t.Fatal("it never ends")
	return nil
}

func TestPagesGoBackWithNothingLostOrTwice(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	f := openAt(t, dir, c, Limits{SegmentBytes: 500})
	var want []string
	write := func(n int) {
		for range n {
			f.Write(LevelInfo, "x", fmt.Sprintf("line %d", len(want)))
			want = append(want, fmt.Sprintf("line %d", len(want)))
		}
	}
	write(23)
	r := NewReader(dir)
	first, err := r.Page(Query{Limit: 4})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the first page", pageTexts(first), []string{"line 22", "line 21", "line 20", "line 19"})
	// Meanwhile more is written, in other files, and those before are compressed.
	write(20)
	sweep(t, f)
	cursor, err := ParseCursor(first.Next.String())
	if err != nil || cursor != *first.Next {
		t.Fatalf("%v, read as %v %v", first.Next, cursor, err)
	}
	got := append(pageTexts(first), readAll(t, r, Query{Limit: 4, Before: &cursor})...)
	if len(got) != 23 {
		t.Fatalf("%d lines: %q", len(got), got)
	}
	for i, text := range got {
		if text != want[22-i] {
			t.Fatalf("%d: %q", i, text)
		}
	}
	if all := readAll(t, NewReader(dir), Query{Limit: 7}); len(all) != 43 {
		t.Fatalf("%d lines in all", len(all))
	}
}

func TestAPageGoesOnPastAFileRemoved(t *testing.T) {
	dir := t.TempDir()
	for d := 1; d <= 3; d++ {
		put(t, dir, fmt.Sprintf("2027010%d-000.jsonl.gz", d), zipped(lineOf(fmt.Sprintf("a%d", d))+lineOf(fmt.Sprintf("b%d", d))))
	}
	r := NewReader(dir)
	page, err := r.Page(Query{Limit: 3})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "the first page", pageTexts(page), []string{"b3", "a3", "b2"})
	if err := os.Remove(filepath.Join(dir, "20270102-000.jsonl.gz")); err != nil {
		t.Fatal(err)
	}
	same(t, "the rest", readAll(t, NewReader(dir), Query{Limit: 3, Before: page.Next}), []string{"b1", "a1"})
}

func TestLinesAreChosenByLevelWordAndTime(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-01T22:00:00Z")
	f := openAt(t, dir, c, Limits{})
	for i, level := range []Level{LevelError, LevelWarn, LevelInfo, LevelInfo} {
		f.Write(level, []string{"relay", "app"}[i%2], fmt.Sprintf("Line %d", i))
		c.add(time.Hour)
	}
	sweep(t, f)
	at := func(s string) time.Time { return newClock(s).at }
	for name, c := range map[string]struct {
		q    Query
		want []string
	}{
		"all":      {Query{}, []string{"Line 3", "Line 2", "Line 1", "Line 0"}},
		"level":    {Query{MinLevel: LevelWarn}, []string{"Line 1", "Line 0"}},
		"word":     {Query{Contains: "lINE 2"}, []string{"Line 2"}},
		"source":   {Query{Contains: "RELAY"}, []string{"Line 2", "Line 0"}},
		"since":    {Query{Since: at("2027-01-02T00:00:00Z")}, []string{"Line 3", "Line 2"}},
		"until":    {Query{Until: at("2027-01-01T23:00:00Z")}, []string{"Line 0"}},
		"between":  {Query{Since: at("2027-01-01T23:00:00Z"), Until: at("2027-01-02T01:00:00Z")}, []string{"Line 2", "Line 1"}},
		"together": {Query{MinLevel: LevelWarn, Contains: "app"}, []string{"Line 1"}},
	} {
		c.q.Limit = 1
		same(t, name, readAll(t, NewReader(dir), c.q), c.want)
	}
}

// A page is no longer than its limits: of lines, of bytes looked through, and of text given.
func TestAPageHasLimits(t *testing.T) {
	dir := t.TempDir()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
	for i := range 100 {
		f.Write(LevelInfo, "x", fmt.Sprintf("%02d %s", i, strings.Repeat("x", 97)))
	}
	page, err := NewReader(dir).Page(Query{Limit: 50, ScanBytes: 1000, Contains: "00 "})
	if err != nil || len(page.Lines) != 0 || page.Next == nil {
		t.Fatalf("looked through: %+v %v", page, err)
	}
	same(t, "found in the end", readAll(t, NewReader(dir), Query{ScanBytes: 1000, Contains: "00 "})[:1], []string{"00 " + strings.Repeat("x", 97)})
	page, err = NewReader(dir).Page(Query{Limit: 50, TextBytes: 1000})
	if err != nil || len(page.Lines) != 10 || page.Next == nil {
		t.Fatalf("text: %d lines %v", len(page.Lines), err)
	}
	// A line longer than that is given all the same.
	page, err = NewReader(dir).Page(Query{Limit: 50, TextBytes: 1, ScanBytes: 1})
	if err != nil || len(page.Lines) != 1 {
		t.Fatalf("%d lines %v", len(page.Lines), err)
	}
}

func TestOnlyTheLogsOwnFilesAndLinesAreRead(t *testing.T) {
	dir := t.TempDir()
	if page, err := NewReader(filepath.Join(dir, "none")).Page(Query{}); err != nil || len(page.Lines) != 0 || page.Next != nil {
		t.Fatalf("no folder: %+v %v", page, err)
	}
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("a")+"not JSON\n"+
		`{"at":"2027-01-02T00:00:00Z","level":"info","from":"x","text":"b","more":[1]}`+"\n"+`{"at":"2027`))
	for _, name := range []string{"20270102-1.jsonl", "20270102-0001.jsonl", "20271302-000.jsonl", "20270103-000.jsonl.bak", "x20270103-000.jsonl", "20270103-000.jsonl.gz.tmp"} {
		put(t, dir, name, []byte(lineOf("not the log's")))
	}
	page, err := NewReader(dir).Page(Query{})
	if err != nil || page.Skipped != 1 || page.Next != nil {
		t.Fatalf("%+v %v", page, err)
	}
	same(t, "texts", pageTexts(page), []string{"b", "a"})
	for _, s := range []string{"", "20270102-000", "20270102-000:-1", "20270102-0:1", "../20270102-000:1", "20270102-000:1x"} {
		if c, err := ParseCursor(s); err == nil {
			t.Errorf("%q is read as %v", s, c)
		}
	}
}
