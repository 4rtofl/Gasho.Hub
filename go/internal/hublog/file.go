// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"time"
	"unicode/utf8"
)

// The run log's files (docs/logs.md), of the form gasho-log of Gasho.Daemon writes too: a line of JSON for each line of
// the log, in files (segments) named <day>-<number>.jsonl, the day in UTC. A segment is one process's, which holds its
// lock while it writes to it, so that a line needs no lock between processes; it keeps its name for good, and only gets
// .gz after it once it is compressed (sweep.go). A line is written at once, by who logs it: nothing is left to write
// when gasho-hub ends, however it does.

// Level is how grave a line is.
type Level int

const (
	LevelError Level = iota + 1
	LevelWarn
	LevelInfo
	// LevelDebug is not written unless asked for (Options.MinLevel).
	LevelDebug
)

var levelNames = map[Level]string{LevelError: "error", LevelWarn: "warn", LevelInfo: "info", LevelDebug: "debug"}

func (l Level) String() string { return levelNames[l] }

// MarshalText writes the level as its name.
func (l Level) MarshalText() ([]byte, error) { return []byte(l.String()), nil }

// UnmarshalText reads the name of a level.
func (l *Level) UnmarshalText(text []byte) error {
	for level, name := range levelNames {
		if name == string(text) {
			*l = level
			return nil
		}
	}
	return fmt.Errorf("not a level: %q", text)
}

// Line is a line of the log. Its keys are written in this order.
type Line struct {
	// At is its time, in UTC, as ISO 8601 writes it.
	At    string `json:"at"`
	Level Level  `json:"level"`
	// From is the part of gasho-hub that wrote it: its package, or "panic".
	From string `json:"from"`
	Text string `json:"text"`
}

const timeForm = "2006-01-02T15:04:05.000Z"

// Limits is how much is kept. What is 0 is as in defaultLimits.
type Limits struct {
	// SegmentBytes is the size from which a segment is followed by another.
	SegmentBytes int64
	// KeepDays is how many days a segment is kept.
	KeepDays int
	// TotalBytes is the size of all the segments from which the oldest go.
	TotalBytes int64
	// LineBytes is the size a text is cut at.
	LineBytes int
}

var defaultLimits = Limits{SegmentBytes: 10 << 20, KeepDays: 30, TotalBytes: 50 << 20, LineBytes: 8 << 10}

// SweepMode is who tidies the folder (sweep.go).
type SweepMode int

const (
	// SweepBeside tidies in a goroutine, as a segment is opened.
	SweepBeside SweepMode = iota
	// SweepOff leaves it to SweepNow.
	SweepOff
)

// Options is how a log is opened.
type Options struct {
	// Dir is its folder, made if it is not there.
	Dir    string
	Limits Limits
	// Now is the clock: time.Now when nil.
	Now func() time.Time
	// MinLevel is the least grave level written: LevelInfo when 0.
	MinLevel Level
	// Redactor hides what is secret: one that knows no secret of its own when nil.
	Redactor *Redactor
	Sweep    SweepMode
}

// retryEvery is how often a folder that cannot be written to is tried again.
const retryEvery = 30 * time.Second

// File is a log in a folder. Writing to it never fails for who writes: a line that cannot be written is counted
// (Dropped), and how many were is written once it can be.
type File struct {
	opts Options

	mu     sync.Mutex
	seg    *segment // nil until one is opened, and while none can be
	tried  time.Time
	why    error  // why no segment could be opened
	lost   uint64 // lines not written since the last written
	closed bool

	dropped atomic.Uint64
	// raw is the file of seg, for a panic, which does not wait for mu (crash). It is the one before until there is
	// another, so that there is always one, and it is closed by who takes it from here.
	raw atomic.Pointer[os.File]

	sweepMu         sync.Mutex
	sweeping, again bool
	// tidying is the goroutine of sweepBeside, for Close, which has it go on to no other file (ending).
	tidying sync.WaitGroup
	ending  atomic.Bool
}

// segment is the file written to, locked.
type segment struct {
	segmentName
	file *os.File
	size int64
	// torn: the last write may have left part of a line, which the next sets apart with a line end.
	torn bool
}

// Open opens the log of a folder. It does not fail: see File.
func Open(o Options) *File {
	l := &o.Limits
	l.SegmentBytes = orElse(l.SegmentBytes, defaultLimits.SegmentBytes)
	l.KeepDays = orElse(l.KeepDays, defaultLimits.KeepDays)
	l.TotalBytes = orElse(l.TotalBytes, defaultLimits.TotalBytes)
	l.LineBytes = orElse(l.LineBytes, defaultLimits.LineBytes)
	o.MinLevel = orElse(o.MinLevel, LevelInfo)
	if o.Now == nil {
		o.Now = time.Now
	}
	if o.Redactor == nil {
		o.Redactor = NewRedactor()
	}
	return &File{opts: o}
}

func orElse[T comparable](v, other T) T {
	var zero T
	if v == zero {
		return other
	}
	return v
}

// Write writes a line, its secrets hidden; false when it could not be.
func (f *File) Write(level Level, from, text string) bool {
	return f.writeRedacted(level, from, f.opts.Redactor.Redact(text))
}

func (f *File) writeRedacted(level Level, from, text string) bool {
	if level > f.opts.MinLevel {
		return true
	}
	// Not to wait for a line that hangs, as Close is under way.
	if f.ending.Load() {
		f.dropped.Add(1)
		return false
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.write(level, from, text)
}

// write writes a line, under mu.
func (f *File) write(level Level, from, text string) bool {
	// Once for the line and its segment: the day may end in between, and a line is looked for in the segment of its day.
	now := f.opts.Now()
	err := f.ready(now)
	if err == nil && f.lost > 0 {
		lines := "lines were"
		if f.lost == 1 {
			lines = "line was"
		}
		note := fmt.Sprintf("%d %s not written (%s)", f.lost, lines, f.opts.Redactor.Redact(fmt.Sprint(f.why)))
		if err = f.seg.append(f.line(now, LevelWarn, "hublog", note)); err == nil {
			f.lost = 0
		}
		// Close may have begun meanwhile: it is another write.
		if err == nil && f.ending.Load() {
			err = errClosed
		}
	}
	if err == nil {
		err = f.seg.append(f.line(now, level, from, text))
	}
	if err != nil {
		f.why = err
		f.lost++
		f.dropped.Add(1)
		return false
	}
	return true
}

// begin opens the segment before there is a line to write. An error is why none could be: it is tried again (ready).
func (f *File) begin() error {
	f.mu.Lock()
	defer f.mu.Unlock()
	err := f.ready(f.opts.Now())
	if err != nil {
		f.why = err
	}
	return err
}

// Dropped is how many lines could not be written.
func (f *File) Dropped() uint64 { return f.dropped.Load() }

// closeWait is how long Close waits, for the tidying and for a line that is being written.
const closeWait = 2 * time.Second

var errClosed = errors.New("the log is closed")

// Close gives the segment back. Once it begins, no new write is done; the one under way, if the disk is so slow that
// Close gives up waiting for it, may still be done after Close returns. The tidying under way ends with the file it is at, and
// is waited for, but not for long, nor is the disk, which may hang: what is left, the next start goes on with.
func (f *File) Close() {
	f.ending.Store(true)
	closed := make(chan struct{})
	Go(func() {
		defer close(closed)
		f.mu.Lock()
		f.closed, f.seg = true, nil
		if file := f.raw.Swap(nil); file != nil {
			_ = file.Close()
		}
		f.mu.Unlock()
		f.tidying.Wait()
	})
	select {
	case <-closed:
	case <-time.After(closeWait):
	}
}

// line is a line of JSON.
func (f *File) line(at time.Time, level Level, from, text string) []byte {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	// It has nothing that cannot be written as JSON.
	_ = e.Encode(Line{At: at.UTC().Format(timeForm), Level: level, From: from, Text: cut(text, f.opts.Limits.LineBytes)})
	return b.Bytes()
}

// cut is text, or its first n bytes (less, not to cut a character) and how many more there were.
func cut(text string, n int) string {
	if len(text) <= n {
		return text
	}
	for n > 0 && !utf8.RuneStart(text[n]) {
		n--
	}
	return fmt.Sprintf("%s…(+%d bytes)", text[:n], len(text)-n)
}

// append writes a line (or what is left of it, after a write that fell short) in one write.
func (s *segment) append(line []byte) error {
	if s.torn {
		line = append([]byte{'\n'}, line...)
	}
	n, err := s.file.Write(line)
	s.size += int64(n)
	if n > 0 {
		s.torn = n < len(line)
	}
	return err
}

// ready opens a segment when there is none, or the one there is is of a day before, or full. A clock set back changes
// none.
func (f *File) ready(now time.Time) error {
	if f.closed || f.ending.Load() {
		return errClosed
	}
	today := dayOf(now)
	if f.seg != nil && today <= f.seg.day && f.seg.size < f.opts.Limits.SegmentBytes {
		return nil
	}
	if f.seg == nil && f.why != nil {
		if since := now.Sub(f.tried); since >= 0 && since < retryEvery {
			return f.why
		}
	}
	f.seg, f.tried = nil, now
	seg, err := openSegment(f.opts.Dir, today, f.opts.Limits.SegmentBytes)
	if err != nil {
		return err
	}
	f.seg = seg
	// The one before is given back, and its lock with it, only once a panic has this one.
	if before := f.raw.Swap(seg.file); before != nil {
		_ = before.Close()
	}
	f.sweepBeside()
	return nil
}

// openSegment opens the segment to write to in dir: one that a process left, of the day and not full, or a new one. Its
// day is today, or the newest day there is when the clock was set back.
func openSegment(dir, today string, full int64) (seg *segment, err error) {
	if err := own(dir); err != nil {
		return nil, err
	}
	err = numbering(dir, func() error {
		seg, err = pickSegment(dir, today, full)
		return err
	})
	return seg, err
}

// numberWait is how long numbering waits for another that does.
const numberWait = time.Second

// numbering runs f while no other does, of any process: under the lock of .new. A segment is made from the reading of the
// folder to its lock so, and a compressed one takes the place of the plain one so (seal): the number of a segment is
// never another's, however a process ends.
func numbering(dir string, f func() error) error {
	gate, err := os.OpenFile(filepath.Join(dir, ".new"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return err
	}
	defer gate.Close()
	for end := time.Now().Add(numberWait); tryLock(gate) == lockBusy; time.Sleep(5 * time.Millisecond) {
		if time.Now().After(end) {
			return errors.New("another process has been giving a number to a file for too long")
		}
	}
	return f()
}

// pickSegment is openSegment, under the lock of numbering.
func pickSegment(dir, today string, full int64) (*segment, error) {
	found, err := segmentsOf(dir)
	if err != nil {
		return nil, err
	}
	next := segmentName{day: today}
	if n := len(found); n > 0 && found[n-1].day >= today {
		next = segmentName{day: found[n-1].day, number: found[n-1].number + 1}
	}
	for i := len(found) - 1; i >= 0 && found[i].day == next.day; i-- {
		// None before one that is done: its lines would be newer than those after it.
		if s := found[i]; !s.plain || s.zipped || isFull(dir, s.segmentName, full) {
			break
		}
		if seg := takeOver(dir, found[i].segmentName, full); seg != nil {
			return seg, nil
		}
	}
	for range 1000 {
		path := filepath.Join(dir, next.file())
		file, err := os.OpenFile(path, os.O_RDWR|os.O_APPEND|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil && !errors.Is(err, fs.ErrExist) {
			return nil, err
		}
		if err == nil {
			// Where files cannot be locked, numbering keeps nobody out: another may have had this number since the folder
			// was read, and it may be compressed already. Its lines are there: then the next number.
			if tryLock(file) != lockBusy && isAt(file, path) {
				if !isThere(path + ".gz") {
					return &segment{segmentName: next, file: file}, nil
				}
				_ = removeLocked(file, path)
			}
			file.Close()
		}
		next.number++
	}
	return nil, fmt.Errorf("%s: no number is free for a file", dir)
}

// takeOver opens a segment that is there, when no process writes to it and it is not full.
func takeOver(dir string, name segmentName, full int64) *segment {
	path := filepath.Join(dir, name.file())
	if !isOwn(path) {
		return nil
	}
	file, err := openPlain(path, os.O_RDWR|os.O_APPEND)
	if err != nil {
		return nil
	}
	if tryLock(file) == lockTaken && isAt(file, path) && !isThere(path+".gz") {
		if st, err := file.Stat(); err == nil && st.Size() < full {
			s := &segment{segmentName: name, file: file, size: st.Size()}
			if s.size == 0 {
				return s
			}
			last := make([]byte, 1)
			if _, err := file.ReadAt(last, s.size-1); err == nil || errors.Is(err, io.EOF) {
				s.torn = last[0] != '\n'
				return s
			}
		}
	}
	file.Close()
	return nil
}

func isFull(dir string, name segmentName, full int64) bool {
	st, err := os.Stat(filepath.Join(dir, name.file()))
	return err == nil && st.Size() >= full
}

// isThere says whether there is anything at path, or it cannot be told.
func isThere(path string) bool {
	_, err := os.Lstat(path)
	return !errors.Is(err, fs.ErrNotExist)
}

// isAt says whether path is still the file opened: not when it was removed meanwhile.
func isAt(file *os.File, path string) bool {
	a, err := file.Stat()
	if err != nil {
		return false
	}
	b, err := os.Lstat(path)
	return err == nil && os.SameFile(a, b)
}

// lockState is how trying to lock a file went.
type lockState int

const (
	lockTaken lockState = iota
	// lockBusy: another has it.
	lockBusy
	// lockUnsupported: files cannot be locked there (some network disks).
	lockUnsupported
)

// tryLock locks a file for this process until it is closed, without waiting. A test puts another in its place.
var tryLock = lockFile

// crash writes the line of a panic: to the file that is open, and nothing else, as the panic may have come from anywhere,
// the log and its clock too. It is on a line of its own, whatever was being written.
func (f *File) crash(text string) {
	line := append([]byte{'\n'}, f.line(time.Now(), LevelError, "panic", text)...)
	// One that was closed since it was taken was followed by another.
	for range 3 {
		file := f.raw.Load()
		if file == nil {
			return
		}
		if _, err := file.Write(line); !errors.Is(err, os.ErrClosed) {
			return
		}
	}
}
