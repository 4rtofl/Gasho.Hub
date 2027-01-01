// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package hublog

import (
	"errors"
	"log"
	"os"
	"sync"
	"time"
)

// The names of the run log (4rtofl/Gasho.Hub#466), which do nothing yet: its tests are written first.

type Level int

const (
	LevelError Level = iota + 1
	LevelWarn
	LevelInfo
	LevelDebug
)

type Line struct {
	At    string
	Level Level
	From  string
	Text  string
}

type Limits struct {
	SegmentBytes int64
	KeepDays     int
	TotalBytes   int64
	LineBytes    int
}

type SweepMode int

const (
	SweepBeside SweepMode = iota
	SweepOff
)

type Options struct {
	Dir      string
	Limits   Limits
	Now      func() time.Time
	MinLevel Level
	Redactor *Redactor
	Sweep    SweepMode
}

type segment struct{ file *os.File }

type File struct {
	opts Options
	mu   sync.Mutex
	seg  *segment
}

type SweepReport struct{ Sealed, Removed, Repaired int }

const retryEvery = 30 * time.Second

type lockState int

const (
	lockTaken lockState = iota
	lockBusy
	lockUnsupported
)

var tryLock = func(*os.File) lockState { return lockTaken }

func Open(o Options) *File                       { return &File{opts: o, seg: &segment{}} }
func (f *File) Write(Level, string, string) bool { return true }
func (f *File) Dropped() uint64                  { return 0 }
func (f *File) Close()                           {}
func (f *File) SweepNow() (SweepReport, error)   { return SweepReport{}, nil }

type Redactor struct{}

func NewRedactor() *Redactor               { return &Redactor{} }
func (r *Redactor) AddSecret(string)       {}
func (r *Redactor) Redact(s string) string { return s }

type Cursor struct{}

func ParseCursor(string) (Cursor, error) { return Cursor{}, nil }
func (c Cursor) String() string          { return "" }
func (c Cursor) before(Cursor) bool      { return false }

type Query struct {
	Before               *Cursor
	Limit                int
	Since, Until         time.Time
	MinLevel             Level
	Contains             string
	ScanBytes, TextBytes int64
}

type Page struct {
	Lines   []Line
	Next    *Cursor
	Skipped int
}

type Reader struct{}

func NewReader(string) *Reader             { return &Reader{} }
func (r *Reader) Page(Query) (Page, error) { return Page{}, errors.New("not yet") }

type saidAt struct{ at time.Time }

var (
	seldomMu    sync.Mutex
	seldomSaid  = map[string]*saidAt{"a": {}}
	seldomEvery = time.Minute
)

func Use(*File, bool) func()                        { return func() {} }
func current() *File                                { return &File{} }
func Begin() func()                                 { return func() {} }
func Start(string)                                  {}
func Local(string)                                  {}
func Warnf(string, ...any)                          {}
func Errorf(string, ...any)                         {}
func Seldomf(string, string, ...any)                {}
func Crash()                                        {}
func Go(f func())                                   { go f() }
func HTTPErrors() *log.Logger                       { return log.Default() }
func Dir() string                                   { return "" }
func defaultDir(string, func(string) string) string { return "" }
