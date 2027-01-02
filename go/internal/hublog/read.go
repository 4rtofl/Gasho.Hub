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
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Cursor is a place in the log: before the byte offset of a segment, unzipped. As a segment keeps its name and is only
// added to, it stays the same place while the log is written to and tidied.
type Cursor struct {
	segmentName
	offset int64
}

func (c Cursor) String() string { return fmt.Sprintf("%s:%d", c.segmentName, c.offset) }

// ParseCursor reads a cursor as String writes it.
func ParseCursor(s string) (Cursor, error) {
	name, offset, _ := strings.Cut(s, ":")
	n, ok := parseSegmentName(name)
	at, err := strconv.ParseInt(offset, 10, 64)
	c := Cursor{n, at}
	if !ok || err != nil || at < 0 || c.String() != s {
		return Cursor{}, fmt.Errorf("not a place in the log: %q", s)
	}
	return c, nil
}

func (c Cursor) before(o Cursor) bool {
	if by := c.compare(o.segmentName); by != 0 {
		return by < 0
	}
	return c.offset < o.offset
}

// Query is what to read of the log: the newest lines, or those before a cursor.
type Query struct {
	Before *Cursor
	// Limit is the most lines of a page: 200 when 0.
	Limit int
	// Since and Until are the times of the lines, Until not included; none when zero.
	Since, Until time.Time
	// MinLevel is the least grave level: any when 0.
	MinLevel Level
	// Contains is a part of a line's text or source, its ASCII letters of either case.
	Contains string
	// ScanBytes is how much of the log a page looks through, at most (8 MiB when 0), and TextBytes how long the texts
	// it gives are together, with their sources (512 KiB when 0), as of gasho-log. A page looks through one line at
	// least, and gives it however long.
	ScanBytes, TextBytes int64
	// shown, if any, is what is given of a text or a source, and what Contains is looked for in (PageRedacted).
	shown func(string) string
	// Raw has the page give the lines as they are in the files too (Page.Raw).
	Raw bool
}

// Page is some lines of the log, the newest first.
type Page struct {
	Lines []Line
	// Raw is each of Lines as it is in its file, without its line end, when it is asked for (Query.Raw).
	Raw [][]byte
	// Next is where to go on from, to older lines: nil when there are none. A page may have a Next and no lines, when
	// what it looked through had none that the query asks for.
	Next *Cursor
	// Skipped is how many lines could not be read (cut short as gasho-hub was killed, or the disk was full), and how
	// many segments could not be whole.
	Skipped int
	// Unread is the segments among those, and Read whether anything of any segment could be read.
	Unread []Unread
	Read   bool
}

// Unread is a segment of which not all could be read.
type Unread struct {
	Name string
	Why  error
}

func (p *Page) miss(s segmentName, why error) {
	p.Skipped++
	p.Unread = append(p.Unread, Unread{s.String(), why})
}

const (
	// longestLine is the size, with its line end, past which a line is not read as one: gasho-hub writes none nearly as long
	// (Limits.LineBytes).
	longestLine = 1 << 20
	// mostUnzipped is how much of a compressed segment is unzipped, which is at once: it is some times the size from
	// which a segment is followed by another (Limits.SegmentBytes).
	mostUnzipped = 32 << 20
)

// Reader reads the log of a folder, while it is written to too. It is for one goroutine at a time.
type Reader struct {
	dir string
	// The segment unzipped last, for the pages after it.
	kept segmentName
	data []byte
	// The size and the time of its file: another may be there by the same name since.
	size    int64
	written time.Time
	// broken is why data is not all of it, if it is not.
	broken error
}

// NewReader reads the log of dir.
func NewReader(dir string) *Reader { return &Reader{dir: dir} }

// Page reads a page. A folder that is not there has no lines.
func (r *Reader) Page(q Query) (Page, error) {
	q.Limit = max(orElse(q.Limit, 200), 1)
	q.ScanBytes = orElse(q.ScanBytes, 8<<20)
	q.TextBytes = orElse(q.TextBytes, 512<<10)
	q.Contains = lowerASCII(q.Contains)
	p := paging{q: &q}
	found, err := segmentsOf(r.dir)
	if err != nil {
		// Windows says the same of a file in its place.
		if errors.Is(err, fs.ErrNotExist) && !isThere(r.dir) {
			err = nil
		}
		return p.page, err
	}
	if !q.Since.IsZero() {
		// Not by the day of a segment: the line of a panic is in the one that was open (File.crash), which may be of any
		// day before. The time a file was written to may be told as somewhat before it was.
		since := q.Since.Add(-2 * time.Second)
		found = slices.DeleteFunc(found, func(s segmentFiles) bool { return r.isOlder(s, since) })
	}
	for i, s := range slices.Backward(found) {
		if q.Before != nil && s.compare(q.Before.segmentName) > 0 {
			continue
		}
		content, end, broken, err := r.open(s.segmentName)
		if errors.Is(err, fs.ErrNotExist) {
			// It went meanwhile: on to the ones before.
			continue
		}
		if err != nil {
			p.page.miss(s.segmentName, err)
			continue
		}
		if broken != nil {
			p.page.miss(s.segmentName, broken)
		} else if end == 0 {
			p.page.Read = true
		}
		if q.Before != nil && s.segmentName == q.Before.segmentName {
			end = min(end, q.Before.offset)
		}
		at, done, err := func() (int64, bool, error) {
			defer content.Close()
			return p.read(content, end)
		}()
		if err != nil {
			p.page.miss(s.segmentName, err)
		}
		if done {
			if at > 0 || i > 0 {
				p.page.Next = &Cursor{s.segmentName, at}
			}
			break
		}
	}
	return p.page, nil
}

// PageRedacted reads a page for who is not to know what Redact hides, though the files have it: a line is found, and
// counted, by what is left of it. Else who asks for one text after another would learn what was hidden by which is found.
func (r *Reader) PageRedacted(q Query) (Page, error) {
	_, redactor, _ := target()
	return r.pageWithout(q, redactor, redactor.Redact)
}

// pageWithout is PageRedacted of a Redactor, whose Redact is redact: a page in which all is hidden that is known to be
// secret once it is read. It is read from the newest line on. When a secret is told meanwhile, the lines before have it
// still, and it is read once more; when another is told then, it is an error, as it may go on so.
func (r *Reader) pageWithout(q Query, redactor *Redactor, redact func(string) string) (Page, error) {
	q.shown = redact
	for range 2 {
		known := redactor.secrets.Load()
		page, err := r.Page(q)
		if err != nil || redactor.secrets.Load() == known {
			return page, err
		}
	}
	return Page{}, errors.New("a secret was told each time that the log was read")
}

// isOlder says whether a segment was last written to before at.
func (r *Reader) isOlder(s segmentFiles, at time.Time) bool {
	path := filepath.Join(r.dir, s.file())
	if !s.plain {
		path += ".gz"
	}
	st, err := os.Stat(path)
	return err == nil && st.ModTime().Before(at)
}

// paging is a page while it is read.
type paging struct {
	q              *Query
	page           Page
	scanned, given int64
}

// read takes the lines of a segment, the last first, from before pos on: done when the page is at one of its limits, and
// at is how far it came.
func (p *paging) read(content io.ReaderAt, pos int64) (at int64, done bool, err error) {
	w := window{r: content}
	for pos > 0 {
		if err := w.show(pos); err != nil {
			return pos, false, err
		}
		end := pos
		// What no line end follows is being written, or was cut short, or is what is left of one that is no line: nothing
		// is said of it.
		isLine := w.buf[pos-1-w.at] == '\n'
		if isLine {
			end--
		}
		// The line end before the longest line is looked for too, to know that it is one.
		start, found, err := w.lineStart(end, max(pos-longestLine-1, 0))
		if err != nil {
			return pos, false, err
		}
		p.page.Read = true
		if isLine && start < end {
			line, at, ok := Line{}, time.Time{}, false
			var text []byte
			if found && pos-start <= longestLine {
				if text, err = w.bytes(start, end); err != nil {
					return pos, false, err
				}
				line, at, ok = parseLine(text)
			}
			if !ok {
				p.page.Skipped++
			} else if p.q.takes(&line, at) {
				size := int64(len(line.Text) + len(line.From))
				if len(p.page.Lines) > 0 && p.given+size > p.q.TextBytes {
					return pos, true, nil
				}
				p.given += size
				p.page.Lines = append(p.page.Lines, line)
				if p.q.Raw {
					p.page.Raw = append(p.page.Raw, bytes.Clone(text))
				}
			}
		}
		p.scanned += pos - start
		pos = start
		if len(p.page.Lines) >= p.q.Limit || p.given >= p.q.TextBytes || p.scanned >= p.q.ScanBytes {
			return pos, true, nil
		}
	}
	return 0, false, nil
}

// window is the part of a segment in memory, which goes back with what is read.
type window struct {
	r   io.ReaderAt
	at  int64 // where buf is
	buf []byte
}

const windowBytes = 64 << 10

// show has what is right before end in the window.
func (w *window) show(end int64) error {
	if end > w.at && end <= w.at+int64(len(w.buf)) {
		return nil
	}
	w.at = max(end-windowBytes, 0)
	if w.buf == nil {
		w.buf = make([]byte, windowBytes)
	}
	w.buf = w.buf[:end-w.at]
	return readAt(w.r, w.buf, w.at)
}

// lineStart is where the line that ends at end starts: after the line end before it. It is looked for back to least, and
// not found when it is before that.
func (w *window) lineStart(end, least int64) (start int64, found bool, err error) {
	for end > least {
		if err := w.show(end); err != nil {
			return 0, false, err
		}
		from := max(w.at, least)
		if i := bytes.LastIndexByte(w.buf[from-w.at:end-w.at], '\n'); i >= 0 {
			return from + int64(i) + 1, true, nil
		}
		end = from
	}
	return least, least == 0, nil
}

// bytes is what is from start to end, until the window is moved.
func (w *window) bytes(start, end int64) ([]byte, error) {
	if start >= w.at && end <= w.at+int64(len(w.buf)) {
		return w.buf[start-w.at : end-w.at], nil
	}
	b := make([]byte, end-start)
	return b, readAt(w.r, b, start)
}

func readAt(r io.ReaderAt, b []byte, at int64) error {
	if n, err := r.ReadAt(b, at); n < len(b) {
		return err
	}
	return nil
}

// parseLine reads a line as the log has it, or with more keys, which a later version may write; false for anything else.
func parseLine(data []byte) (l Line, at time.Time, ok bool) {
	// Not into a Line, which would take keys in any case, and for "" what is not there.
	var parts map[string]json.RawMessage
	if !utf8.Valid(data) || json.Unmarshal(data, &parts) != nil {
		return l, at, false
	}
	var level string
	for key, to := range map[string]*string{"at": &l.At, "level": &level, "from": &l.From, "text": &l.Text} {
		part := parts[key]
		if len(part) == 0 || part[0] != '"' || json.Unmarshal(part, to) != nil {
			return l, at, false
		}
	}
	if l.Level.UnmarshalText([]byte(level)) != nil {
		return l, at, false
	}
	at, err := time.Parse(timeForm, l.At)
	// Parse takes other forms too, as of an hour of one digit.
	return l, at, err == nil && at.Format(timeForm) == l.At
}

// takes says whether the query asks for a line, which is as it is shown from then on.
func (q *Query) takes(l *Line, at time.Time) bool {
	if q.MinLevel != 0 && l.Level > q.MinLevel || !q.Since.IsZero() && at.Before(q.Since) || !q.Until.IsZero() && !at.Before(q.Until) {
		return false
	}
	if q.shown != nil {
		l.Text, l.From = q.shown(l.Text), q.shown(l.From)
	}
	return q.Contains == "" || strings.Contains(lowerASCII(l.Text), q.Contains) || strings.Contains(lowerASCII(l.From), q.Contains)
}

// lowerASCII is s with its ASCII letters in lower case, and the rest as it is (as the apps in other languages do).
func lowerASCII(s string) string {
	b := []byte(s)
	for i, c := range b {
		if c >= 'A' && c <= 'Z' {
			b[i] = c + 'a' - 'A'
		}
	}
	return string(b)
}

// segmentContent is what a segment holds, unzipped.
type segmentContent interface {
	io.ReaderAt
	io.Closer
}

// inMemory is the content of a compressed one.
type inMemory struct{ *bytes.Reader }

func (inMemory) Close() error { return nil }

// open opens a segment, whose content is size bytes: the plain file, which is read as far as it is asked for; or, as it goes
// only once the compressed one is there, that one, unzipped. One that is damaged, or far too large, is read as far as it
// can be, and broken is why no further.
func (r *Reader) open(name segmentName) (content segmentContent, size int64, broken, err error) {
	path := filepath.Join(r.dir, name.file())
	file, err := openPlain(path, os.O_RDONLY)
	if err == nil {
		st, err := file.Stat()
		if err == nil && (st.Size() > 0 || !isThere(path+".gz")) {
			return file, st.Size(), nil, nil
		}
		_ = file.Close()
		if err != nil {
			return nil, 0, nil, err
		}
		// An empty one beside its compressed one is nothing (seal).
	} else if !errors.Is(err, fs.ErrNotExist) && !isThere(path+".gz") {
		// With the compressed one there, it may be going: Windows refuses to open such a file.
		return nil, 0, nil, err
	}
	if file, err = openPlain(path+".gz", os.O_RDONLY); err != nil {
		return nil, 0, nil, err
	}
	defer file.Close()
	st, err := file.Stat()
	if err != nil {
		return nil, 0, nil, err
	}
	if r.data == nil || r.kept != name || r.size != st.Size() || !r.written.Equal(st.ModTime()) {
		// Given back first, not to have two.
		r.data = nil
		r.data, r.broken = unzip(file)
		r.kept, r.size, r.written = name, st.Size(), st.ModTime()
	}
	return inMemory{bytes.NewReader(r.data)}, int64(len(r.data)), r.broken, nil
}

func unzip(from io.Reader) (data []byte, broken error) {
	z, err := gzip.NewReader(from)
	if err != nil {
		return []byte{}, err
	}
	var b bytes.Buffer
	_, err = b.ReadFrom(io.LimitReader(z, mostUnzipped+1))
	if b.Len() > mostUnzipped {
		b.Truncate(mostUnzipped)
		return b.Bytes(), fmt.Errorf("it is larger than %d bytes", mostUnzipped)
	}
	return b.Bytes(), err
}
