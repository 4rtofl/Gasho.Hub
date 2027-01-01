// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"slices"
	"strings"
	"sync"
	"testing"
	"time"
)

// clock is a time a test sets.
type clock struct {
	mu sync.Mutex
	at time.Time
}

func newClock(at string) *clock {
	t, err := time.Parse(time.RFC3339, at)
	if err != nil {
		panic(err)
	}
	return &clock{at: t}
}

func (c *clock) now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.at
}

func (c *clock) add(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.at = c.at.Add(d)
}

const day = 24 * time.Hour

// openAt opens a log in dir at the time of c, that tidies only when the test says so (SweepNow).
func openAt(t *testing.T, dir string, c *clock, limits Limits) *File {
	t.Helper()
	f := Open(Options{Dir: dir, Limits: limits, Now: c.now, Sweep: SweepOff})
	t.Cleanup(f.Close)
	return f
}

// names is what is in dir, but for the locks of the tidying and of the numbers.
func names(t *testing.T, dir string) []string {
	t.Helper()
	entries, err := os.ReadDir(dir)
	if err != nil {
		t.Fatal(err)
	}
	out := []string{}
	for _, e := range entries {
		if e.Name() != ".sweep" && e.Name() != ".new" {
			out = append(out, e.Name())
		}
	}
	return out
}

func same(t *testing.T, what string, got, want []string) {
	t.Helper()
	if !slices.Equal(got, want) {
		t.Fatalf("%s: got %q, want %q", what, got, want)
	}
}

// content is the bytes of a segment, unzipped.
func content(t *testing.T, file string) []byte {
	t.Helper()
	f, err := os.Open(file)
	if err != nil {
		t.Fatal(err)
	}
	defer f.Close()
	var r io.Reader = f
	if strings.HasSuffix(file, ".gz") {
		if r, err = gzip.NewReader(f); err != nil {
			t.Fatal(err)
		}
	}
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatal(err)
	}
	return data
}

// texts is the texts of the lines of a segment; every line must be read.
func texts(t *testing.T, file string) []string {
	t.Helper()
	out := []string{}
	for line := range strings.Lines(string(content(t, file))) {
		if line == "\n" {
			continue
		}
		var l struct{ Text string }
		if err := json.Unmarshal([]byte(line), &l); err != nil {
			t.Fatalf("%s: %q: %v", file, line, err)
		}
		out = append(out, l.Text)
	}
	return out
}

func sweep(t *testing.T, f *File) SweepReport {
	t.Helper()
	r, err := f.SweepNow()
	if err != nil {
		t.Fatal(err)
	}
	return r
}

// put writes a file of dir.
func put(t *testing.T, dir, name string, data []byte) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(dir, name), data, 0o600); err != nil {
		t.Fatal(err)
	}
}

func zipped(s string) []byte {
	var b bytes.Buffer
	w := gzip.NewWriter(&b)
	_, _ = io.WriteString(w, s)
	_ = w.Close()
	return b.Bytes()
}

func lineOf(text string) string {
	return fmt.Sprintf(`{"at":"2027-01-01T00:00:00.000Z","level":"info","from":"x","text":%q}`+"\n", text)
}

func TestALineHasItsTimeLevelAndSource(t *testing.T) {
	dir := filepath.Join(t.TempDir(), "logs", "gasho-hub")
	f := openAt(t, dir, newClock("2027-01-02T03:04:05.678Z"), Limits{})
	f.Write(LevelWarn, "relay", "a <b> & \"c\"\nd")
	want := `{"at":"2027-01-02T03:04:05.678Z","level":"warn","from":"relay","text":"a <b> & \"c\"\nd"}` + "\n"
	if got := string(content(t, filepath.Join(dir, "20270102-000.jsonl"))); got != want {
		t.Fatalf("got %q, want %q", got, want)
	}
	if runtime.GOOS == "windows" {
		return
	}
	for path, want := range map[string]os.FileMode{dir: 0o700, filepath.Join(dir, "20270102-000.jsonl"): 0o600} {
		if st, err := os.Stat(path); err != nil || st.Mode().Perm() != want {
			t.Errorf("%s: %v %v, want %v", path, st.Mode().Perm(), err, want)
		}
	}
}

func TestAFolderOthersMayReadIsNarrowed(t *testing.T) {
	if runtime.GOOS == "windows" {
		t.Skip("no permissions of this kind")
	}
	dir := filepath.Join(t.TempDir(), "logs")
	if err := os.Mkdir(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{}).Write(LevelInfo, "x", "a")
	if st, err := os.Stat(dir); err != nil || st.Mode().Perm() != 0o700 {
		t.Fatalf("%v %v", st.Mode(), err)
	}
}

func TestADebugLineIsNotWrittenUnlessAskedFor(t *testing.T) {
	dir := t.TempDir()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
	f.Write(LevelDebug, "x", "small")
	f.Write(LevelInfo, "x", "told")
	same(t, "texts", texts(t, filepath.Join(dir, "20270102-000.jsonl")), []string{"told"})
}

// Condition 2: the day before is compressed once a line is written on the next, and has all its lines.
func TestTheDayBeforeIsCompressedWithAllItsLines(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-01T23:59:58Z")
	f := openAt(t, dir, c, Limits{})
	var want []string
	for i := range 50 {
		want = append(want, fmt.Sprintf("line %d", i))
		f.Write(LevelInfo, "x", want[i])
	}
	before := content(t, filepath.Join(dir, "20270101-000.jsonl"))
	c.add(2 * time.Second)
	f.Write(LevelInfo, "x", "the next day")
	if r := sweep(t, f); r.Sealed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl"})
	if after := content(t, filepath.Join(dir, "20270101-000.jsonl.gz")); !bytes.Equal(before, after) {
		t.Errorf("unzipped, it is %d bytes, not the %d written", len(after), len(before))
	}
	same(t, "the day before", texts(t, filepath.Join(dir, "20270101-000.jsonl.gz")), want)
	same(t, "the day", texts(t, filepath.Join(dir, "20270102-000.jsonl")), []string{"the next day"})
}

// The same, by the goroutine that tidies as gasho-hub runs.
func TestTheDayBeforeIsCompressedBesideTheWriting(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-01T12:00:00Z")
	f := Open(Options{Dir: dir, Now: c.now})
	defer f.Close()
	f.Write(LevelInfo, "x", "a")
	c.add(day)
	f.Write(LevelInfo, "x", "b")
	want := []string{"20270101-000.jsonl.gz", "20270102-000.jsonl"}
	for end := time.Now().Add(10 * time.Second); ; time.Sleep(5 * time.Millisecond) {
		if got := names(t, dir); slices.Equal(got, want) {
			return
		} else if time.Now().After(end) {
			t.Fatalf("got %q, want %q", got, want)
		}
	}
}

// Condition 3: only the files past 30 days go.
func TestOnlyWhatIsPastThirtyDaysGoes(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-03-01T12:00:00Z")
	old := func(days int) string {
		return c.now().Add(-time.Duration(days)*day).Format("20060102") + "-000.jsonl.gz"
	}
	for _, days := range []int{40, 31, 30, 29} {
		put(t, dir, old(days), zipped(lineOf("old")))
	}
	put(t, dir, "notes.txt", []byte("not the log's"))
	put(t, dir, "20200101-0.jsonl.gz", []byte("nor this"))
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	c.add(time.Hour)
	if r := sweep(t, f); r.Removed != 2 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20200101-0.jsonl.gz", old(30), old(29), "20270301-000.jsonl", "notes.txt"})
}

// Condition 4: over the total, the oldest go first, and the one being written stays.
func TestOverTheTotalTheOldestGoAndTheOneBeingWrittenStays(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-10T12:00:00Z")
	one := zipped(strings.Repeat(lineOf("x"), 20))
	for d := 1; d <= 5; d++ {
		put(t, dir, fmt.Sprintf("2027010%d-000.jsonl.gz", d), one)
	}
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "now")
	now, err := os.Stat(filepath.Join(dir, "20270110-000.jsonl"))
	if err != nil {
		t.Fatal(err)
	}
	// Room for three of the old beside it, to the byte; then for one byte less.
	f.opts.Limits.TotalBytes = now.Size() + 3*int64(len(one))
	if r := sweep(t, f); r.Removed != 2 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270103-000.jsonl.gz", "20270104-000.jsonl.gz", "20270105-000.jsonl.gz", "20270110-000.jsonl"})
	f.opts.Limits.TotalBytes--
	if r := sweep(t, f); r.Removed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270104-000.jsonl.gz", "20270105-000.jsonl.gz", "20270110-000.jsonl"})
	// Smaller than the one being written alone: it stays.
	f.opts.Limits.TotalBytes = 1
	sweep(t, f)
	same(t, "files", names(t, dir), []string{"20270110-000.jsonl"})
	f.Write(LevelInfo, "x", "still")
	same(t, "texts", texts(t, filepath.Join(dir, "20270110-000.jsonl")), []string{"now", "still"})
}

func TestAFileOverItsSizeIsFollowedByAnother(t *testing.T) {
	dir := t.TempDir()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{SegmentBytes: 200})
	var want []string
	for i := range 9 {
		want = append(want, fmt.Sprintf("%d %s", i, strings.Repeat("x", 30)))
		f.Write(LevelInfo, "x", want[i])
	}
	sweep(t, f)
	files := names(t, dir)
	if len(files) < 3 || files[0] != "20270102-000.jsonl.gz" || strings.HasSuffix(files[len(files)-1], ".gz") {
		t.Fatalf("files: %q", files)
	}
	var got []string
	for _, name := range files {
		got = append(got, texts(t, filepath.Join(dir, name))...)
	}
	same(t, "texts", got, want)
}

// The number of a file grows past three digits, and the order is by the number.
func TestTheNumberGrowsPastThreeDigits(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	put(t, dir, "20270102-999.jsonl.gz", zipped(lineOf("999")))
	openAt(t, dir, c, Limits{SegmentBytes: 10}).Write(LevelInfo, "x", "1000")
	f := openAt(t, dir, c, Limits{SegmentBytes: 10})
	f.Write(LevelInfo, "x", "1001")
	same(t, "files", names(t, dir), []string{"20270102-1000.jsonl", "20270102-1001.jsonl", "20270102-999.jsonl.gz"})
	page, err := NewReader(dir).Page(Query{Limit: 10})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "texts", pageTexts(page), []string{"1001", "1000", "999"})
}

// A file left by a process that ended is gone on with; a line cut short is set apart.
func TestAFileLeftIsGoneOnWith(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("before")+`{"at":"2027-01-0`))
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "after")
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl"})
	page, err := NewReader(dir).Page(Query{Limit: 10})
	if err != nil || page.Skipped != 1 {
		t.Fatalf("%+v %v", page, err)
	}
	same(t, "texts", pageTexts(page), []string{"after", "before"})
}

// A file another process writes to is left to it, and not tidied.
func TestAFileOfAnotherProcessIsLeftToIt(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	a, b := openAt(t, dir, c, Limits{}), openAt(t, dir, c, Limits{})
	a.Write(LevelInfo, "x", "a")
	b.Write(LevelInfo, "x", "b")
	sweep(t, b)
	a.Write(LevelInfo, "x", "a again")
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl", "20270102-001.jsonl"})
	a.Close()
	sweep(t, b)
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl.gz", "20270102-001.jsonl"})
	same(t, "a's", texts(t, filepath.Join(dir, "20270102-000.jsonl.gz")), []string{"a", "a again"})
}

// The number another process took, and whose file it compressed, between the reading of the folder and the making of the
// file, is not taken again: the compressed one would be written over.
func TestANumberCompressedMeanwhileIsNotTakenAgain(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	put(t, dir, "20270102-000.jsonl", []byte(lineOf("first")))
	lock := tryLock
	defer func() { tryLock = lock }()
	tryLock = func(f *os.File) lockState {
		if filepath.Base(f.Name()) == "20270102-000.jsonl" {
			// The folder was read: 001 is next.
			tryLock = lock
			put(t, dir, "20270102-001.jsonl.gz", zipped(lineOf("another's")))
			return lockBusy
		}
		return lock(f)
	}
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "mine")
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl", "20270102-001.jsonl.gz", "20270102-002.jsonl"})
	f.Close()
	if r := sweep(t, openAt(t, dir, c, Limits{})); r.Sealed != 2 || r.Repaired != 0 {
		t.Errorf("%+v", r)
	}
	same(t, "the other's", texts(t, filepath.Join(dir, "20270102-001.jsonl.gz")), []string{"another's"})
}

// So it is when the process that took it ended before it gave it back: the empty file it left is not written over the
// compressed one, nor to.
func TestAnEmptyFileBesideACompressedOneIsNothing(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	put(t, dir, "20270102-000.jsonl", nil)
	put(t, dir, "20270102-000.jsonl.gz", zipped(lineOf("another's")))
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "mine")
	page, err := NewReader(dir).Page(Query{})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "read before it is tidied", pageTexts(page), []string{"mine", "another's"})
	sweep(t, f)
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl.gz", "20270102-001.jsonl"})
	same(t, "the other's", texts(t, filepath.Join(dir, "20270102-000.jsonl.gz")), []string{"another's"})
}

// holdNumbers holds the lock under which a number is given to a file, as another process does.
func holdNumbers(t *testing.T, dir string) (release func()) {
	t.Helper()
	gate, err := os.OpenFile(filepath.Join(dir, ".new"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if lockFile(gate) != lockTaken {
		t.Fatal("it is held")
	}
	return func() { gate.Close() }
}

// A file is given its number by one process at a time. One that cannot be within a second is as one that cannot be
// written.
func TestANumberIsGivenByOneAtATime(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	release := holdNumbers(t, dir)
	f := openAt(t, dir, c, Limits{})
	started := time.Now()
	if f.Write(LevelInfo, "x", "a") || f.Dropped() != 1 {
		t.Errorf("%d not written", f.Dropped())
	}
	if d := time.Since(started); d < 900*time.Millisecond || d > 5*time.Second {
		t.Errorf("it waited %v", d)
	}
	same(t, "files", names(t, dir), []string{})
	release()
	c.add(retryEvery)
	// Held for less than that, it is waited for.
	release = holdNumbers(t, dir)
	time.AfterFunc(100*time.Millisecond, release)
	if !f.Write(LevelInfo, "x", "b") {
		t.Error("not written again")
	}
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl"})
}

// Nor is a compressed file put in the place of the plain one while another process gives a number.
func TestACompressedFileTakesItsPlaceUnderTheSameLock(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	put(t, dir, "20270101-000.jsonl", []byte(lineOf("a")))
	f := openAt(t, dir, c, Limits{})
	release := holdNumbers(t, dir)
	if r, err := f.SweepNow(); err == nil || r.Sealed != 0 {
		t.Errorf("%+v %v", r, err)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl"})
	release()
	if r := sweep(t, f); r.Sealed != 1 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz"})
}

// A panic while the log goes on to another file is written to the one before, which is given back only after.
func TestAPanicWhileTheFileChangesIsWritten(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	lock := tryLock
	defer func() { tryLock = lock }()
	tryLock = func(file *os.File) lockState {
		if filepath.Base(file.Name()) == "20270103-000.jsonl" {
			f.crash("boom")
		}
		return lock(file)
	}
	c.add(day)
	f.Write(LevelInfo, "x", "b")
	same(t, "the day before", texts(t, filepath.Join(dir, "20270102-000.jsonl")), []string{"a", "boom"})
	same(t, "the day", texts(t, filepath.Join(dir, "20270103-000.jsonl")), []string{"b"})
	// So it is when there is no other to go on to.
	c.add(day)
	release := holdNumbers(t, dir)
	defer release()
	tryLock = lock
	f.Write(LevelInfo, "x", "lost")
	f.crash("boom again")
	same(t, "the day", texts(t, filepath.Join(dir, "20270103-000.jsonl")), []string{"b", "boom again"})
}

// The line of a panic is on a line of its own, though one before it was cut short. The empty line that makes, when none
// was, is not said to be anything.
func TestAPanicStartsALine(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	f.crash("one")
	if _, err := f.raw.Load().WriteString(`{"at":"cut`); err != nil {
		t.Fatal(err)
	}
	f.crash("two")
	if got := string(content(t, filepath.Join(dir, "20270102-000.jsonl"))); !strings.Contains(got, "\n\n{") || !strings.Contains(got, "cut\n{") {
		t.Errorf("%q", got)
	}
	page, err := NewReader(dir).Page(Query{})
	if err != nil || page.Skipped != 1 {
		t.Errorf("%d skipped, %v", page.Skipped, err)
	}
	same(t, "texts", pageTexts(page), []string{"two", "one", "a"})
}

// A panic adds its line to the file that is open, and does nothing else: it opens none, though the day is over, and takes
// the time from the clock of the system.
func TestAPanicOnlyAddsItsLine(t *testing.T) {
	dir, c := t.TempDir(), newClock("2020-01-02T00:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	c.add(day)
	f.crash("boom")
	same(t, "files", names(t, dir), []string{"20200102-000.jsonl"})
	// Its time is later than the day of its file, where a search by time finds it all the same.
	page, err := NewReader(dir).Page(Query{Since: time.Now().Add(-time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	same(t, "texts", pageTexts(page), []string{"boom"})
}

// The day is over while a line is written: its time is of the day of its file, where a search by time looks for it.
func TestALineIsInTheFileOfItsDay(t *testing.T) {
	dir, at := t.TempDir(), newClock("2027-01-01T23:59:59.999Z").at
	f := Open(Options{Dir: dir, Sweep: SweepOff, Now: func() time.Time {
		defer func() { at = at.Add(day) }()
		return at
	}})
	defer f.Close()
	for range 3 {
		f.Write(LevelInfo, "x", "a")
	}
	lines := 0
	for _, name := range names(t, dir) {
		for line := range strings.Lines(string(content(t, filepath.Join(dir, name)))) {
			lines++
			var l Line
			if err := json.Unmarshal([]byte(line), &l); err != nil || strings.ReplaceAll(l.At[:10], "-", "") != name[:8] {
				t.Errorf("%s has %s (%v)", name, l.At, err)
			}
		}
	}
	if lines != 3 {
		t.Errorf("%d lines", lines)
	}
}

// Closing it does not wait for a tidying that does not end (a disk that hangs).
func TestClosingWaitsForTheTidyingOnlySoLong(t *testing.T) {
	f := Open(Options{Dir: t.TempDir(), Sweep: SweepOff})
	f.tidying.Add(1)
	defer f.tidying.Done()
	closesInTwoSeconds(t, f)
}

// Nor for what the tidying says of its failure, which holds the log while the disk hangs.
func TestClosingWaitsForALineOnlySoLong(t *testing.T) {
	dir := t.TempDir()
	f := Open(Options{Dir: dir, Sweep: SweepOff})
	f.Write(LevelInfo, "x", "a")
	r := hangs(t, f)
	// A folder in the place of what was cut short: it cannot be removed.
	if err := os.MkdirAll(filepath.Join(dir, "20270101-000.jsonl.gz.0123456789abcdef.tmp", "x"), 0o700); err != nil {
		t.Fatal(err)
	}
	f.opts.Sweep = SweepBeside
	f.sweepBeside()
	for end := time.Now().Add(10 * time.Second); f.mu.TryLock(); time.Sleep(time.Millisecond) {
		f.mu.Unlock()
		if time.Now().After(end) {
			t.Fatal("nothing is said of the failure")
		}
	}
	closesInTwoSeconds(t, f)
	r.Close()
	f.tidying.Wait()
}

// hangs has the disk of a log hang: a write to it ends only once r is read, or closed.
func hangs(t *testing.T, f *File) (r *os.File) {
	t.Helper()
	r, w, err := os.Pipe()
	if err != nil {
		t.Fatal(err)
	}
	// Full.
	_ = w.SetWriteDeadline(time.Now().Add(100 * time.Millisecond))
	if _, err := w.Write(make([]byte, 4<<20)); !errors.Is(err, os.ErrDeadlineExceeded) {
		t.Fatal(err)
	}
	_ = w.SetWriteDeadline(time.Time{})
	f.seg.file = w
	_ = f.raw.Swap(w).Close()
	return r
}

// The one write under way as Close gives up may be done after it; any that is asked for after Close began is refused, and
// does not wait.
func TestOnlyTheWriteUnderWayIsDoneAfterClosing(t *testing.T) {
	f := Open(Options{Dir: t.TempDir(), Sweep: SweepOff})
	f.Write(LevelInfo, "x", "a")
	r := hangs(t, f)
	defer r.Close()
	// What was lost before is said first: that is the one write.
	f.lost, f.why = 1, errors.New("the disk was full")
	underWay := make(chan bool, 1)
	go func() { underWay <- f.Write(LevelInfo, "x", "after it") }()
	for end := time.Now().Add(10 * time.Second); f.mu.TryLock(); time.Sleep(time.Millisecond) {
		f.mu.Unlock()
		if time.Now().After(end) {
			t.Fatal("it does not hang")
		}
	}
	closesInTwoSeconds(t, f)
	refused := make(chan bool, 1)
	go func() { refused <- !f.Write(LevelInfo, "x", "new") }()
	select {
	case ok := <-refused:
		if !ok {
			t.Error("a new one is written")
		}
	case <-time.After(time.Second):
		t.Error("a new one waits")
	}
	// The disk goes on: to the end, which is once it is closed.
	_ = r.SetReadDeadline(time.Now().Add(10 * time.Second))
	data, err := io.ReadAll(r)
	if err != nil {
		t.Fatalf("it is not closed: %v", err)
	}
	said := string(bytes.TrimLeft(data, "\x00"))
	if strings.Count(said, "\n") != 1 || !strings.Contains(said, "1 line was not written (the disk was full)") {
		t.Errorf("%q", said)
	}
	if <-underWay {
		t.Error("the line after it is written")
	}
	if f.Write(LevelInfo, "x", "new") {
		t.Error("written once it is closed")
	}
}

// So it is of a line itself: it is written, and who wrote it is told so.
func TestTheLineUnderWayMayBeWrittenAfterClosing(t *testing.T) {
	f := Open(Options{Dir: t.TempDir(), Sweep: SweepOff})
	f.Write(LevelInfo, "x", "a")
	r := hangs(t, f)
	defer r.Close()
	underWay := make(chan bool, 1)
	go func() { underWay <- f.Write(LevelInfo, "x", "under way") }()
	for f.mu.TryLock() {
		f.mu.Unlock()
		time.Sleep(time.Millisecond)
	}
	closesInTwoSeconds(t, f)
	_ = r.SetReadDeadline(time.Now().Add(10 * time.Second))
	data, err := io.ReadAll(r)
	if said := string(bytes.TrimLeft(data, "\x00")); err != nil || strings.Count(said, "\n") != 1 || !strings.Contains(said, `"text":"under way"`) {
		t.Errorf("%q %v", said, err)
	}
	if !<-underWay {
		t.Error("it is said not to be")
	}
}

func closesInTwoSeconds(t *testing.T, f *File) {
	t.Helper()
	closed := make(chan struct{})
	started := time.Now()
	go func() {
		defer close(closed)
		f.Close()
	}()
	select {
	case <-closed:
		if d := time.Since(started); d < 1500*time.Millisecond {
			t.Errorf("it waited %v", d)
		}
	case <-time.After(3 * time.Second):
		t.Error("it waits on")
	}
}

// Once it is being closed, the tidying ends with the file it is at: the next start does the rest.
func TestATidyingEndsAsTheLogIsClosed(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-10T00:00:00Z")
	for d := 1; d <= 4; d++ {
		put(t, dir, fmt.Sprintf("2027010%d-000.jsonl", d), []byte(lineOf("old")))
	}
	lock := tryLock
	defer func() { tryLock = lock }()
	reached, goOn := make(chan struct{}), make(chan struct{})
	tryLock = func(f *os.File) lockState {
		if filepath.Base(f.Name()) == "20270101-000.jsonl" {
			close(reached)
			<-goOn
		}
		return lockFile(f)
	}
	f := Open(Options{Dir: dir, Now: c.now})
	f.Write(LevelInfo, "x", "a")
	<-reached
	closed := make(chan struct{})
	go func() {
		defer close(closed)
		f.Close()
	}()
	time.Sleep(200 * time.Millisecond)
	close(goOn)
	<-closed
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl", "20270103-000.jsonl", "20270104-000.jsonl", "20270110-000.jsonl"})
}

// Two that write, change files and tidy at once lose nothing.
func TestTwoThatWriteAtOnceLoseNothing(t *testing.T) {
	dir := t.TempDir()
	const lines = 1000
	var wait sync.WaitGroup
	for w := range 2 {
		f := Open(Options{Dir: dir, Limits: Limits{SegmentBytes: 4096}})
		defer f.Close()
		wait.Go(func() {
			for i := range lines {
				f.Write(LevelInfo, "x", fmt.Sprintf("%d %d", w, i))
			}
			if n := f.Dropped(); n != 0 {
				t.Errorf("%d: %d lines were not written", w, n)
			}
		})
	}
	wait.Wait()
	// The tidying may be under way still: one of the two files of a segment then counts.
	found := map[string]int{}
	r := NewReader(dir)
	q := Query{Limit: 300}
	for {
		page, err := r.Page(q)
		if err != nil || page.Skipped != 0 {
			t.Fatalf("%d skipped, %v", page.Skipped, err)
		}
		for _, l := range page.Lines {
			found[l.Text]++
		}
		if page.Next == nil {
			break
		}
		q.Before = page.Next
	}
	if len(found) != 2*lines {
		t.Fatalf("%d lines, want %d", len(found), 2*lines)
	}
	for text, n := range found {
		if n != 1 {
			t.Fatalf("%q is there %d times", text, n)
		}
	}
}

// The clock set back changes no file, and the lines keep the clock's time.
func TestTheClockSetBackChangesNoFile(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-02T12:00:00Z")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "a")
	c.add(-3 * day)
	f.Write(LevelInfo, "x", "b")
	f.Close()
	openAt(t, dir, c, Limits{}).Write(LevelInfo, "x", "c")
	same(t, "files", names(t, dir), []string{"20270102-000.jsonl"})
	file := filepath.Join(dir, "20270102-000.jsonl")
	same(t, "texts", texts(t, file), []string{"a", "b", "c"})
	if !strings.Contains(string(content(t, file)), `"at":"2026-12-30T12:00:00.000Z"`) {
		t.Error("the time of the clock is not kept")
	}
}

// A tidying cut short is made good by the next.
func TestATidyingCutShortIsMadeGood(t *testing.T) {
	dir, c := t.TempDir(), newClock("2027-01-05T00:00:00Z")
	whole := lineOf("a") + lineOf("b")
	put(t, dir, "20270101-000.jsonl", []byte(whole))
	put(t, dir, "20270101-000.jsonl.gz.0123456789abcdef.tmp", []byte("cut short"))
	put(t, dir, "20270102-000.jsonl", []byte(whole))
	put(t, dir, "20270102-000.jsonl.gz", zipped(whole))
	put(t, dir, "20270103-000.jsonl", []byte(whole))
	put(t, dir, "20270103-000.jsonl.gz", zipped(whole)[:20])
	f := openAt(t, dir, c, Limits{})
	if r := sweep(t, f); r.Sealed != 3 || r.Repaired != 2 {
		t.Errorf("%+v", r)
	}
	same(t, "files", names(t, dir), []string{"20270101-000.jsonl.gz", "20270102-000.jsonl.gz", "20270103-000.jsonl.gz"})
	for _, name := range names(t, dir) {
		if got := string(content(t, filepath.Join(dir, name))); got != whole {
			t.Errorf("%s: %q", name, got)
		}
	}
}

// Each time a file is compressed, it is to a new one of its own, until which has its name. Only then is it as old as
// what it holds: before, its age tells whether anything still writes it.
func TestAFileIsCompressedToOneOfItsOwn(t *testing.T) {
	dir, c, old := t.TempDir(), newClock("2027-01-05T00:00:00Z"), time.Now().Add(-50*time.Hour).Truncate(time.Second)
	lock := tryLock
	defer func() { tryLock = lock }()
	seen := map[string]bool{}
	tryLock = func(file *os.File) lockState {
		if filepath.Base(file.Name()) == ".new" {
			all, _ := filepath.Glob(filepath.Join(dir, "*.tmp"))
			for _, path := range all {
				seen[filepath.Base(path)] = true
				if st, err := os.Stat(path); err != nil || time.Since(st.ModTime()) > time.Hour {
					t.Errorf("%s is as old as what it holds: %v", path, err)
				}
			}
		}
		return lock(file)
	}
	f := openAt(t, dir, c, Limits{})
	for range 2 {
		path := filepath.Join(dir, "20270104-000.jsonl")
		put(t, dir, "20270104-000.jsonl", []byte(lineOf("a")))
		if err := os.Chtimes(path, time.Time{}, old); err != nil {
			t.Fatal(err)
		}
		if r := sweep(t, f); r.Sealed != 1 {
			t.Fatalf("%+v", r)
		}
		if st, err := os.Stat(path + ".gz"); err != nil || !st.ModTime().Equal(old) {
			t.Errorf("it is not as old as what it holds: %v", err)
		}
	}
	for name := range seen {
		if ok, _ := regexp.MatchString(`^20270104-000\.jsonl\.gz\.[0-9a-f]{16}\.tmp$`, name); !ok {
			t.Errorf("%q", name)
		}
	}
	if len(seen) != 2 {
		t.Errorf("%v", seen)
	}
}

// Where files cannot be locked, each process has a file of its own, and only what is two days old is tidied.
func TestWhereFilesCannotBeLocked(t *testing.T) {
	lock := tryLock
	tryLock = func(*os.File) lockState { return lockUnsupported }
	defer func() { tryLock = lock }()
	dir, c := t.TempDir(), newClock("2027-01-02T00:00:00Z")
	c.at = time.Now()
	today := c.now().UTC().Format("20060102")
	openAt(t, dir, c, Limits{}).Write(LevelInfo, "x", "a")
	f := openAt(t, dir, c, Limits{})
	f.Write(LevelInfo, "x", "b")
	put(t, dir, "20200101-000.jsonl", []byte(lineOf("old")))
	if err := os.Chtimes(filepath.Join(dir, "20200101-000.jsonl"), time.Time{}, time.Now().Add(-3*day)); err != nil {
		t.Fatal(err)
	}
	f.opts.Limits.KeepDays = 100000
	sweep(t, f)
	same(t, "files", names(t, dir), []string{"20200101-000.jsonl.gz", today + "-000.jsonl", today + "-001.jsonl"})
}

// Condition 5: what cannot be written is counted, and nothing else.
func TestWhereItCannotBeWrittenLinesAreCountedOnly(t *testing.T) {
	t.Run("a file is in the folder's place", func(t *testing.T) {
		dir, c := filepath.Join(t.TempDir(), "logs"), newClock("2027-01-02T00:00:00Z")
		if err := os.WriteFile(dir, nil, 0o600); err != nil {
			t.Fatal(err)
		}
		f := openAt(t, dir, c, Limits{})
		if f.Write(LevelInfo, "x", "a") || f.Write(LevelInfo, "x", "b") || f.Dropped() != 2 {
			t.Fatalf("%d not written", f.Dropped())
		}
		// Once it can be, how many were lost is said; it is tried again every 30 s.
		if err := os.Remove(dir); err != nil {
			t.Fatal(err)
		}
		if f.Write(LevelInfo, "x", "c") {
			t.Error("tried again at once")
		}
		c.add(retryEvery)
		if !f.Write(LevelInfo, "x", "d") {
			t.Fatal("not written again")
		}
		got := texts(t, filepath.Join(dir, "20270102-000.jsonl"))
		if len(got) != 2 || !strings.HasPrefix(got[0], "3 lines were not written (") || got[1] != "d" {
			t.Fatalf("%q", got)
		}
	})
	t.Run("the folder may not be written to", func(t *testing.T) {
		if runtime.GOOS == "windows" || os.Getuid() == 0 {
			t.Skip("it may be written to all the same")
		}
		dir := t.TempDir()
		if err := os.Chmod(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		defer os.Chmod(dir, 0o700)
		f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
		if f.Write(LevelInfo, "x", "a") || f.Dropped() != 1 {
			t.Fatalf("%d not written", f.Dropped())
		}
		if _, err := f.SweepNow(); err == nil {
			t.Error("tidied")
		}
	})
	t.Run("the disk is full", func(t *testing.T) {
		full, err := os.OpenFile("/dev/full", os.O_WRONLY, 0)
		if err != nil {
			t.Skip("no /dev/full")
		}
		dir := t.TempDir()
		f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{})
		f.Write(LevelInfo, "x", "before")
		disk := f.seg.file
		f.seg.file = full
		if f.Write(LevelInfo, "x", "lost") || f.Dropped() != 1 {
			t.Fatalf("%d not written", f.Dropped())
		}
		f.seg.file = disk
		full.Close()
		f.Write(LevelInfo, "x", "after")
		got := texts(t, filepath.Join(dir, "20270102-000.jsonl"))
		if len(got) != 3 || got[0] != "before" || !strings.HasPrefix(got[1], "1 line was not written (") || got[2] != "after" {
			t.Fatalf("%q", got)
		}
	})
}

// Condition 6: a token in an error is not in the file; paths and the ids of sessions are.
func TestATokenInAnErrorIsNotInTheFile(t *testing.T) {
	const inURL = "https://user:p(w)@example.com/a(b)/x?session=private-value"
	const registered, token = "registered-secret-value", "Q29udHJvbC1QbGFuZS1Ub2tlbl8xMjM0NTY3ODkwYWI"
	const path, session = "/home/rg/.local/share/gasho/hub.db", "0b5f7a52-1c1e-4f39-9a57-0e6a4c0a9d11"
	dir := t.TempDir()
	secrets := NewRedactor()
	secrets.AddSecret(registered)
	f := Open(Options{Dir: dir, Redactor: secrets, Sweep: SweepOff})
	defer f.Close()
	err := errors.New("dial ws://hub:7742/ws?t=" + token + ": refused")
	f.Write(LevelError, "x", fmt.Sprintf("%s of session %s: %v; %s; %s; %s ; Authorization: Bearer %s", path, session, err, token, registered, inURL, token))
	data := string(content(t, filepath.Join(dir, names(t, dir)[0])))
	for _, secret := range []string{registered, token, "p(w)", "private-value"} {
		if strings.Contains(data, secret) {
			t.Errorf("%q is in %s", secret, data)
		}
	}
	for _, kept := range []string{path, session, "refused"} {
		if !strings.Contains(data, kept) {
			t.Errorf("%q is not in %s", kept, data)
		}
	}
}

// A long text is cut after what is secret is hidden, and never within a character.
func TestALongTextIsCut(t *testing.T) {
	dir := t.TempDir()
	f := openAt(t, dir, newClock("2027-01-02T00:00:00Z"), Limits{LineBytes: 100})
	const token = "Q29udHJvbC1QbGFuZS1Ub2tlbl8xMjM0NTY3ODkwYWI"
	f.Write(LevelInfo, "x", strings.Repeat("a", 80)+" "+token+" "+strings.Repeat("b", 100))
	f.Write(LevelInfo, "x", strings.Repeat("あ", 40))
	got := texts(t, filepath.Join(dir, "20270102-000.jsonl"))
	if strings.Contains(got[0], "Q29") || !strings.HasPrefix(got[0], strings.Repeat("a", 80)+" … bb") || !strings.HasSuffix(got[0], "…(+85 bytes)") {
		t.Errorf("%q", got[0])
	}
	if want := strings.Repeat("あ", 33) + "…(+21 bytes)"; got[1] != want {
		t.Errorf("got %q, want %q", got[1], want)
	}
}
