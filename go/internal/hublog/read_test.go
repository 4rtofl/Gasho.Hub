// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"fmt"
	"os"
	"path/filepath"
	"runtime"
	"slices"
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
	// As they are of the clock of the test.
	for _, name := range names(t, dir) {
		if err := os.Chtimes(filepath.Join(dir, name), time.Time{}, at("2027-01-02T01:00:00Z")); err != nil {
			t.Fatal(err)
		}
	}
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
	page, err = NewReader(dir).Page(Query{Limit: 50, TextBytes: 10 * 101})
	if err != nil || len(page.Lines) != 10 || page.Next == nil {
		t.Fatalf("text: %d lines %v", len(page.Lines), err)
	}
	// A line longer than that is given all the same.
	page, err = NewReader(dir).Page(Query{Limit: 50, TextBytes: 1, ScanBytes: 1})
	if err != nil || len(page.Lines) != 1 {
		t.Fatalf("%d lines %v", len(page.Lines), err)
	}
}

// The limits not given are those of gasho-log: 512 KiB of texts and their sources, among others.
func TestAPageHasTheLimitsOfGashoLog(t *testing.T) {
	dir := t.TempDir()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
	for range 100 {
		f.Write(LevelInfo, strings.Repeat("s", 1024), strings.Repeat("x", 7*1024))
	}
	page, err := NewReader(dir).Page(Query{})
	if err != nil || len(page.Lines) != 64 || page.Next == nil {
		t.Fatalf("%d lines, %v", len(page.Lines), err)
	}
}

// read64 reads a page, and says how much was allocated for it.
func read64(t *testing.T, r *Reader, q Query) (Page, uint64) {
	t.Helper()
	var before, after runtime.MemStats
	runtime.ReadMemStats(&before)
	page, err := r.Page(q)
	runtime.ReadMemStats(&after)
	if err != nil {
		t.Fatal(err)
	}
	return page, after.TotalAlloc - before.TotalAlloc
}

// Of a file that is far too large, no more is read than a page looks through.
func TestAPageReadsNoMoreOfAFileThanItLooksThrough(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "20270101-000.jsonl", []byte(lineOf("old")))
	file, err := os.Create(filepath.Join(dir, "20270102-000.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	defer file.Close()
	const size = 64 << 20
	if err := file.Truncate(size); err != nil {
		t.Fatal(err)
	}
	if _, err := file.WriteAt([]byte("\n"+lineOf("new")), size); err != nil {
		t.Fatal(err)
	}
	r := NewReader(dir)
	page, took := read64(t, r, Query{Limit: 1})
	same(t, "texts", pageTexts(page), []string{"new"})
	if took > 16<<20 {
		t.Errorf("%d MB for one line", took>>20)
	}
	// What is no line, however long, is gone past in pages too, and counted once.
	skipped, pages := 0, 0
	for page.Next != nil {
		before := page.Next
		if page, took = read64(t, r, Query{Before: before}); took > 32<<20 {
			t.Errorf("%d MB for a page", took>>20)
		}
		if page.Next != nil && !page.Next.before(*before) {
			t.Fatalf("%v does not go back from %v", page.Next, before)
		}
		skipped += page.Skipped
		pages++
	}
	same(t, "the last page", pageTexts(page), []string{"old"})
	if skipped != 1 || pages < size/(16<<20) {
		t.Errorf("%d skipped in %d pages", skipped, pages)
	}
}

// What a line end is not at the end of is being written: none of it is read, nor is it counted, however long it is.
func TestALongEndOfAFileIsNotALine(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("a")+strings.Repeat("x", 3<<20)))
	page, _ := read64(t, NewReader(dir), Query{ScanBytes: 1 << 20})
	if len(page.Lines) != 0 || page.Next == nil || page.Skipped != 0 {
		t.Errorf("it does not count as looked through: %+v", page)
	}
	same(t, "texts", readAll(t, NewReader(dir), Query{ScanBytes: 1 << 20}), []string{"a"})
}

// A compressed file that is far larger unzipped, or damaged, is read only so far, and counted.
func TestACompressedFileIsUnzippedOnlySoFar(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "20270101-000.jsonl.gz", append(zipped(lineOf("a")), bytes.Repeat(zipped(strings.Repeat("x", 1<<20)), 128)...))
	page, took := read64(t, NewReader(dir), Query{ScanBytes: 1 << 30})
	same(t, "texts", pageTexts(page), []string{"a"})
	if page.Skipped != 1 || took > 300<<20 {
		t.Errorf("%d skipped, %d MB", page.Skipped, took>>20)
	}
	// So it is each time, of the same Reader too.
	r := NewReader(dir)
	for n := range 2 {
		if page, _ := read64(t, r, Query{}); page.Skipped != 1 {
			t.Errorf("%d: %d skipped", n, page.Skipped)
		}
	}
	whole := zipped(lineOf("a") + lineOf("b"))
	put(t, dir, "20270101-000.jsonl.gz", whole[:len(whole)-6])
	r = NewReader(dir)
	for n := range 2 {
		if page, _ := read64(t, r, Query{}); page.Skipped != 1 || len(page.Lines) != 2 {
			t.Errorf("damaged, %d: %+v", n, page)
		}
	}
}

// A line is as long as it is wherever it is in its file: one of 1 MiB with its line end is the longest that is read.
func TestTheLongestLineIsTheSameEverywhere(t *testing.T) {
	for _, c := range []struct {
		size int
		read bool
	}{{longestLine - 1, true}, {longestLine, true}, {longestLine + 1, false}, {longestLine + 2, false}} {
		long := lineOf(strings.Repeat("x", c.size-len(lineOf(""))))
		if len(long) != c.size {
			t.Fatal(len(long))
		}
		for where, before := range map[string]string{"first": "", "after another": lineOf("a")} {
			dir := t.TempDir()
			put(t, dir, "20270102-000.jsonl", []byte(before+long+lineOf("b")))
			page, err := NewReader(dir).Page(Query{TextBytes: 1 << 30})
			if err != nil {
				t.Fatal(err)
			}
			lines, skipped := 1+strings.Count(before, "\n"), 1
			if c.read {
				lines, skipped = lines+1, 0
			}
			if len(page.Lines) != lines || page.Skipped != skipped || page.Next != nil {
				t.Errorf("%d bytes, %s: %d lines, %d skipped, %v", c.size, where, len(page.Lines), page.Skipped, page.Next)
			}
		}
	}
}

// A search by time finds the line of a panic in whichever file it went to, of a day before, compressed since or not: the
// files it passes over are those last written to before.
func TestASearchByTimePassesOverOnlyWhatIsOlder(t *testing.T) {
	dir, c := t.TempDir(), newClock("2020-01-02T00:00:00Z")
	a, b, old := openAt(t, dir, c, Limits{}), openAt(t, dir, c, Limits{}), time.Now().Add(-48*time.Hour)
	a.Write(LevelInfo, "x", "a")
	b.Write(LevelInfo, "x", "b")
	// Its line says a later time than that of the file, by which it is told that it is not read.
	put(t, dir, "20200103-000.jsonl", []byte(strings.ReplaceAll(lineOf("not read"), "2027-01-01", "2999-01-01")))
	if err := os.Chtimes(filepath.Join(dir, "20200103-000.jsonl"), time.Time{}, old); err != nil {
		t.Fatal(err)
	}
	a.crash("boom")
	since := Query{Since: time.Now().Add(-time.Hour)}
	same(t, "texts", readAll(t, NewReader(dir), since), []string{"boom"})
	a.Close()
	b.Close()
	c.add(3 * day)
	f := openAt(t, dir, c, Limits{})
	before, err := os.Stat(filepath.Join(dir, "20200102-000.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	time.Sleep(20 * time.Millisecond)
	if r := sweep(t, f); r.Sealed != 3 {
		t.Fatalf("%+v", r)
	}
	if after, err := os.Stat(filepath.Join(dir, "20200102-000.jsonl.gz")); err != nil || !after.ModTime().Equal(before.ModTime()) {
		t.Errorf("compressed, it is of another time: %v", err)
	}
	same(t, "compressed", readAll(t, NewReader(dir), since), []string{"boom"})
}

func TestOnlyTheLogsOwnFilesAndLinesAreRead(t *testing.T) {
	dir := t.TempDir()
	if page, err := NewReader(filepath.Join(dir, "none")).Page(Query{}); err != nil || len(page.Lines) != 0 || page.Next != nil {
		t.Fatalf("no folder: %+v %v", page, err)
	}
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("a")+"not JSON\n"+
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"b","more":[1]}`+"\n"+`{"at":"2027`))
	for _, name := range []string{"20270102-1.jsonl", "20270102-0001.jsonl", "20271302-000.jsonl", "20270103-000.jsonl.bak", "x20270103-000.jsonl", "20270103-000.jsonl.gz.0123456789abcdef.tmp"} {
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

// A folder that is not there is a log without lines; what is no folder is not read, on Windows too.
func TestWhatIsNoFolderIsNotALogWithoutLines(t *testing.T) {
	dir := t.TempDir()
	if page, err := NewReader(filepath.Join(dir, "none")).Page(Query{}); err != nil || len(page.Lines) != 0 || page.Next != nil {
		t.Errorf("not there: %+v %v", page, err)
	}
	file := filepath.Join(dir, "file")
	if err := os.WriteFile(file, nil, 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := NewReader(file).Page(Query{}); err == nil {
		t.Error("a file was read as a folder")
	}
}

// What lacks a part that each line has, or has it of another kind or form, is no line, as of gasho-log.
func TestALineHasAllItsPartsInTheirForm(t *testing.T) {
	for _, line := range []string{
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","text":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":null}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":5}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":["x"],"text":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","TEXT":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"loud","from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":null,"from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","from":"x","text":"x"}`,
		`{"level":"info","from":"x","text":"x"}`,
		`{"at":1798848000000,"level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00.0000Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00,000Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T0:00:00.000Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T09:00:00.000+09:00","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-02-29T00:00:00.000Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T24:00:00.000Z","level":"info","from":"x","text":"x"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"` + "\xff" + `"}`,
		`{"at":"2027-01-02T00:00:00.000Z","level":"info","from":"x","text":"x"} x`,
		`["at"]`, `null`, `{}`,
	} {
		dir := t.TempDir()
		put(t, dir, "20270102-000.jsonl", []byte(line+"\n"+lineOf("a")))
		page, err := NewReader(dir).Page(Query{})
		if err != nil || page.Skipped != 1 || !slices.Equal(pageTexts(page), []string{"a"}) {
			t.Errorf("%q: %+v %v", line, page, err)
		}
	}
	// In any order, of what JSON may write otherwise, and empty.
	dir := t.TempDir()
	put(t, dir, "20270102-000.jsonl", []byte(`{ "text": "", "from": "", "level": "\u0069nfo", "at": "2027-01-02T00:00:00.000Z" }`+"\n"))
	if page, err := NewReader(dir).Page(Query{}); err != nil || page.Skipped != 0 || len(page.Lines) != 1 {
		t.Errorf("%+v %v", page, err)
	}
}

// A compressed file that is another by now, as after one of the same name was removed, is unzipped again.
func TestACompressedFileThatIsAnotherByNowIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "20270102-000.jsonl.gz")
	r := NewReader(dir)
	read := func(what string, data []byte, written int64, skipped int, want ...string) {
		t.Helper()
		put(t, dir, filepath.Base(path), data)
		if err := os.Chtimes(path, time.Time{}, time.Unix(written, 0)); err != nil {
			t.Fatal(err)
		}
		page, err := r.Page(Query{})
		if err != nil || page.Skipped != skipped || !slices.Equal(pageTexts(page), want) {
			t.Errorf("%s: %+v %v", what, page, err)
		}
	}
	whole := zipped(lineOf("a") + lineOf("b"))
	read("damaged", whole[:5], 1, 1)
	read("another size", whole, 1, 0, "b", "a")
	same := zipped(lineOf("c") + lineOf("d"))
	if len(same) != len(whole) {
		t.Fatalf("%d and %d bytes", len(same), len(whole))
	}
	read("another time", same, 2, 0, "d", "c")
}

// A page is read from the newest line on: when a secret is told meanwhile, the lines before have it still, and the page is
// read once more; when another is told then, it is not given.
func TestAPageDuringWhichASecretIsToldIsReadAgain(t *testing.T) {
	dir := t.TempDir()
	put(t, dir, "20270101-000.jsonl", []byte(lineOf("older")))
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("asked by contoso-7 and contoso-8")))
	for name, c := range map[string]struct {
		contains string
		// known is told before, and told one after another, each time that the older line is come to.
		known, told []string
		want        []string
		failed      bool
	}{
		"none":             {"", nil, nil, []string{"older", "asked by contoso-7 and contoso-8"}, false},
		"one":              {"", nil, []string{"contoso-7"}, []string{"older", "asked by … and contoso-8"}, false},
		"one sought":       {"contoso-7", nil, []string{"contoso-7"}, nil, false},
		"each time":        {"", nil, []string{"contoso-7", "contoso-8"}, nil, true},
		"one known, again": {"", []string{"contoso-7"}, []string{"contoso-7", "contoso-7"}, []string{"older", "asked by … and contoso-8"}, false},
		"one too short":    {"", nil, []string{"x", "x"}, []string{"older", "asked by contoso-7 and contoso-8"}, false},
	} {
		redactor := NewRedactor()
		for _, s := range c.known {
			redactor.AddSecret(s)
		}
		left := c.told
		page, err := NewReader(dir).pageWithout(Query{Contains: c.contains}, redactor, func(text string) string {
			if text == "older" && len(left) > 0 {
				redactor.AddSecret(left[0])
				left = left[1:]
			}
			return redactor.Redact(text)
		})
		got := pageTexts(page)
		slices.Reverse(got)
		if (err != nil) != c.failed || !slices.Equal(got, c.want) {
			t.Errorf("%s: %q %v", name, got, err)
		}
	}
}
