// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math/rand/v2"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// SweepReport is what a tidying did.
type SweepReport struct {
	// Sealed is how many segments were compressed, and Repaired how many of them had been before, in a tidying that was
	// cut short.
	Sealed, Repaired int
	// Removed is how many went, past the days kept or over the total.
	Removed int
}

// unlockedAge is how long a segment is to have been left alone to be taken for one whose process ended, where files
// cannot be locked.
const unlockedAge = 48 * time.Hour

// sweepBeside tidies in a goroutine; asked for while one does, it tidies once more.
func (f *File) sweepBeside() {
	if f.opts.Sweep == SweepOff {
		return
	}
	f.sweepMu.Lock()
	defer f.sweepMu.Unlock()
	if f.sweeping {
		f.again = true
		return
	}
	f.sweeping = true
	f.tidying.Add(1)
	Go(func() {
		defer f.tidying.Done()
		for {
			if _, err := f.SweepNow(); err != nil {
				f.Write(LevelWarn, "hublog", fmt.Sprintf("cannot tidy the log: %v", err))
			}
			f.sweepMu.Lock()
			again := f.again && !f.ending.Load()
			f.again, f.sweeping = false, again
			f.sweepMu.Unlock()
			if !again {
				return
			}
		}
	})
}

// SweepNow tidies the folder, unless another process (or goroutine) is: the segments whose process ended, or went on to
// another, are compressed; then those compressed go, past the days kept, and the oldest first while all are over the
// total. A segment a process writes to is left as it is, and so is, on Windows, one that a program has open: the next
// tidying finds it. What fails does not stop the rest; the first error is given. As the log is closed, it goes on to no
// other file.
func (f *File) SweepNow() (report SweepReport, first error) {
	failed := func(err error) {
		if first == nil && err != nil && !errors.Is(err, fs.ErrNotExist) && !inUse(err) {
			first = err
		}
	}
	dir := f.opts.Dir
	gate, err := os.OpenFile(filepath.Join(dir, ".sweep"), os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		return report, err
	}
	defer gate.Close()
	locks := tryLock(gate)
	if locks == lockBusy {
		return report, nil
	}
	failed(removeCutShort(dir, locks))
	found, err := segmentsOf(dir)
	if err != nil {
		return report, err
	}
	f.mu.Lock()
	var own segmentName
	if f.seg != nil {
		own = f.seg.segmentName
	}
	f.mu.Unlock()
	oldest := dayOf(f.opts.Now().AddDate(0, 0, -f.opts.Limits.KeepDays))
	remove := func(s *segmentFiles) {
		if err := os.Remove(filepath.Join(dir, s.file()+".gz")); err != nil {
			failed(err)
			return
		}
		s.zipped = false
		report.Removed++
	}
	// First those past their days, which make room for what is compressed.
	for i := range found {
		if s := &found[i]; s.zipped && !s.plain && s.day < oldest {
			remove(s)
		}
	}
	for i := range found {
		s := &found[i]
		if f.ending.Load() {
			return report, first
		}
		if !s.plain || s.segmentName == own {
			continue
		}
		done, err := seal(dir, s.segmentName)
		failed(err)
		if !done {
			continue
		}
		report.Sealed++
		if s.zipped {
			report.Repaired++
		}
		s.plain, s.zipped = false, true
		if s.day < oldest {
			remove(s)
		}
	}
	var total int64
	sizes := make([]int64, len(found))
	for i, s := range found {
		for _, c := range []struct {
			there bool
			end   string
		}{{s.plain, ""}, {s.zipped, ".gz"}} {
			if c.there {
				if st, err := os.Stat(filepath.Join(dir, s.file()+c.end)); err == nil {
					sizes[i] += st.Size()
				}
			}
		}
		total += sizes[i]
	}
	for i := range found {
		if total <= f.opts.Limits.TotalBytes {
			break
		}
		if s := &found[i]; s.zipped && !s.plain {
			if remove(s); !s.zipped {
				total -= sizes[i]
			}
		}
	}
	return report, first
}

// newTmpName is what the segment at path is compressed to until it is whole: path.gz.0123456789abcdef.tmp, another each
// time. So who gives it its name gives it to what it wrote, whoever else is at the same segment.
func newTmpName(path string) string { return fmt.Sprintf("%s.gz.%016x.tmp", path, rand.Uint64()) }

func isTmpName(name string) bool {
	base, id, ok := strings.Cut(name, ".jsonl.gz.")
	if !ok {
		return false
	}
	id, ok = strings.CutSuffix(id, ".tmp")
	if !ok || len(id) != 16 || strings.Trim(id, "0123456789abcdef") != "" {
		return false
	}
	_, ok = parseSegmentName(base)
	return ok
}

// removeCutShort removes what a tidying cut short left half written. Where files cannot be locked, another process may
// be writing it: only what is old goes.
func removeCutShort(dir string, locks lockState) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, e := range entries {
		if !isTmpName(e.Name()) || !e.Type().IsRegular() {
			continue
		}
		if locks == lockUnsupported {
			if st, err := e.Info(); err != nil || time.Since(st.ModTime()) < unlockedAge {
				continue
			}
		}
		if rerr := os.Remove(filepath.Join(dir, e.Name())); err == nil {
			err = rerr
		}
	}
	return err
}

// seal compresses a segment: its lock is held until it is done, so that no process takes it meanwhile, and the
// compressed one is whole before it is given its name. false when a process writes to it, or it is gone.
func seal(dir string, name segmentName) (done bool, err error) {
	path := filepath.Join(dir, name.file())
	file, err := openPlain(path, os.O_RDONLY)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return false, nil
		}
		return false, err
	}
	defer file.Close()
	switch tryLock(file) {
	case lockBusy:
		return false, nil
	case lockUnsupported:
		if st, err := file.Stat(); err != nil || time.Since(st.ModTime()) < unlockedAge {
			return false, err
		}
	}
	if !isAt(file, path) {
		return false, nil
	}
	// An empty one beside its compressed one is a number taken twice, by a process that ended before it gave it back
	// (pickSegment, where files cannot be locked): the lines are in the compressed one.
	if st, err := file.Stat(); err != nil {
		return false, err
	} else if st.Size() == 0 && isThere(path+".gz") {
		return true, numbering(dir, func() error { return removeLocked(file, path) })
	}
	st, err := file.Stat()
	if err != nil {
		return false, err
	}
	tmp := newTmpName(path)
	if err := zip(file, tmp); err != nil {
		return false, err
	}
	err = numbering(dir, func() error {
		if err := rename(tmp, path+".gz"); err != nil {
			return err
		}
		// By its time, a search knows that it has no line as new (Reader.Page); without it, it is only read for nothing.
		// Not before it has its name: until then, its age tells whether anything still writes it (removeCutShort).
		_ = os.Chtimes(path+".gz", time.Time{}, st.ModTime())
		// When it is not removed, both are there: the next tidying does it again.
		return removeLocked(file, path)
	})
	if err != nil {
		_ = os.Remove(tmp)
		return false, err
	}
	return true, nil
}

// zip writes a file compressed as the new file to, on the disk before it returns; to is not left when it fails.
func zip(from io.Reader, to string) (err error) {
	out, err := os.OpenFile(to, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := out.Close(); err == nil {
			err = cerr
		}
		if err != nil {
			_ = os.Remove(to)
		}
	}()
	w := gzip.NewWriter(out)
	if _, err := io.Copy(w, from); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return out.Sync()
}
