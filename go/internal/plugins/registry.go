// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package plugins

import (
	"cmp"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"github.com/fsnotify/fsnotify"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// MaxFiles is a plugin's files, at most.
	MaxFiles = 500
	// MaxBytes is a plugin's files together, at most.
	MaxBytes int64 = 20 * 1024 * 1024
	// keepVersions is the versions kept per plugin in the cache.
	keepVersions = 5
	// settle: a build writes several files in a row: the folders are read again this long after the last change.
	settle = 300 * time.Millisecond
	// linkPoll: how often the links in the plugins folder are read, for a link pointed elsewhere, or whose folder was
	// made or replaced. On macOS, fsnotify (kqueue) watches what a link in a watched folder points at, not the link: a
	// link taken away and made again with the same name says nothing. inotify (Linux) and the FSEvents of the Rust
	// gasho-hub's notify say it. And the folder a link's folder is in is not watched (rewatch).
	linkPoll = 2 * time.Second
	// askAgain: how long after a file missing from the cache had the folders read again another one may: while the copy
	// cannot be made again, every request finds it missing.
	askAgain = 2 * time.Second
)

// Revision is a version of a plugin that passed the checks.
type Revision struct {
	// Hash is the first 16 hex digits of the SHA-256 of its files.
	Hash     string
	Manifest *Object
	// Dir is its copy in the cache.
	Dir string
	// Components are its components of plugin API 2 (gasho-plugin.json `wasm`), in the order of WasmParts.
	Components []Component
	// files is its files, by their path relative to Dir ("/" between folders).
	files map[string]bool
}

// Component is a component of a plugin (plugin API 2): its part, its file, and the SHA-256 (64 lowercase hex digits)
// and size of its bytes. The SHA-256 names it: gasho-daemon and the apps get it by it (PluginComponent of the
// protocol: part, sha256, size).
type Component struct {
	Part   string `json:"part"`
	File   string `json:"-"`
	SHA256 string `json:"sha256"`
	Size   int64  `json:"size"`
}

// Entry is a plugin folder, as the registry last read it.
type Entry struct {
	ID string
	// Dev: a link to a folder being developed.
	Dev bool
	// Revision is the version in use: nil when no version of it passed the checks.
	Revision *Revision
	// Error is why the folder (or its newest files) cannot be used.
	Error string
}

func (e Entry) same(o Entry) bool {
	if e.ID != o.ID || e.Dev != o.Dev || e.Error != o.Error || (e.Revision == nil) != (o.Revision == nil) {
		return false
	}
	// A manifest and the components are made from the files (whose hash it is) and the folder's name (the id).
	return e.Revision == nil || e.Revision.Hash == o.Revision.Hash && e.Revision.Dir == o.Revision.Dir
}

// nodeError is an error of the file system as Node.js says it ("ENOENT: no such file or directory, scandir '...'").
func nodeError(err error, syscallName, path string) string {
	errno, ok := sys.Errno(err)
	if !ok {
		return err.Error()
	}
	var code, text string
	switch errno {
	case syscall.EPERM:
		code, text = "EPERM", "operation not permitted"
	case syscall.ENOENT:
		code, text = "ENOENT", "no such file or directory"
	case syscall.EIO:
		code, text = "EIO", "i/o error"
	case syscall.EACCES:
		code, text = "EACCES", "permission denied"
	case syscall.ENOTDIR:
		code, text = "ENOTDIR", "not a directory"
	case syscall.EISDIR:
		code, text = "EISDIR", "illegal operation on a directory"
	case syscall.EMFILE:
		code, text = "EMFILE", "too many open files"
	case syscall.ELOOP:
		code, text = "ELOOP", "too many symbolic links encountered"
	default:
		return err.Error()
	}
	return fmt.Sprintf("%s: %s, %s '%s'", code, text, syscallName, path)
}

type fileOf struct {
	rel  string
	size int64
}

// filesOf is the files of a folder, relative to it, sorted; links inside it are left out.
func filesOf(root string) ([]fileOf, error) {
	var out []fileOf
	var total int64
	var walk func(dir, prefix string) error
	walk = func(dir, prefix string) error {
		list, err := os.ReadDir(dir)
		if err != nil && len(list) == 0 {
			return errors.New(nodeError(err, "scandir", dir))
		}
		for _, d := range list {
			rel := d.Name()
			if prefix != "" {
				rel = prefix + "/" + rel
			}
			path := filepath.Join(dir, d.Name())
			switch {
			case d.IsDir():
				if err := walk(path, rel); err != nil {
					return err
				}
			case d.Type().IsRegular():
				st, err := os.Stat(path)
				if err != nil {
					return errors.New(nodeError(err, "stat", path))
				}
				total += st.Size()
				out = append(out, fileOf{rel, st.Size()})
				if len(out) > MaxFiles {
					return fmt.Errorf("ファイルが多すぎます（%d個まで）。", MaxFiles)
				}
				if total > MaxBytes {
					return fmt.Errorf("ファイルが大きすぎます（合わせて %dMB まで）。", MaxBytes/1024/1024)
				}
			}
		}
		return nil
	}
	if err := walk(root, ""); err != nil {
		return nil, err
	}
	slices.SortFunc(out, func(a, b fileOf) int { return strings.Compare(a.rel, b.rel) })
	return out, nil
}

func mtimeMs(st fs.FileInfo) float64 { return float64(st.ModTime().UnixNano()) / 1e6 }

// Building says whether a plugin folder being developed is in the middle of a build: the SDK's build takes its
// gasho-plugin.json away first and writes it again last, so while it is missing or older than another file, the
// build is not done.
func Building(folder string) bool {
	st, err := os.Stat(filepath.Join(folder, "gasho-plugin.json"))
	if err != nil {
		return true
	}
	manifest := mtimeMs(st)
	var walk func(dir string) bool
	walk = func(dir string) bool {
		list, _ := os.ReadDir(dir)
		for _, d := range list {
			if d.IsDir() {
				if walk(filepath.Join(dir, d.Name())) {
					return true
				}
			} else if d.Type().IsRegular() {
				if info, err := d.Info(); err == nil && mtimeMs(info) > manifest+1 {
					return true
				}
			}
		}
		return false
	}
	return walk(folder)
}

// File is a file of a plugin, read.
type File struct {
	Rel  string
	Data []byte
}

// Read is what a plugin folder holds when it passed the checks.
type Read struct {
	Manifest   *Object
	Hash       string
	Files      []File
	Components []Component
}

// ReadPluginFolder reads and checks a plugin folder: its manifest, and its files with their hash. name is the name
// of its folder, which must be its id ("" to not check it).
func ReadPluginFolder(folder, name string) (Read, error) {
	list, err := filesOf(folder)
	if err != nil {
		return Read{}, err
	}
	// A file listed may be gone when it is read (the folder is replaced meanwhile); the change is read again.
	files := make([]File, 0, len(list))
	rels := map[string]bool{}
	var manifest []byte
	hasManifest := false
	for _, f := range list {
		path := filepath.Join(folder, f.rel)
		data, err := os.ReadFile(path)
		if err != nil {
			return Read{}, errors.New(nodeError(err, "open", path))
		}
		files = append(files, File{f.rel, data})
		rels[f.rel] = true
		if f.rel == "gasho-plugin.json" {
			manifest, hasManifest = data, true
		}
	}
	if !hasManifest {
		return Read{}, errors.New("gasho-plugin.json がありません。")
	}
	raw, err := Decode(manifest)
	if err != nil {
		return Read{}, errors.New("gasho-plugin.json を JSON として読めません。")
	}
	m, err := CheckManifest(raw, name, rels)
	if err != nil {
		return Read{}, err
	}
	h := sha256.New()
	for _, f := range files {
		h.Write([]byte(f.Rel))
		h.Write([]byte{0})
		h.Write([]byte(strconv.Itoa(len(f.Data))))
		h.Write([]byte{0})
		h.Write(f.Data)
	}
	return Read{Manifest: m, Hash: hex.EncodeToString(h.Sum(nil))[:16], Files: files, Components: componentsOf(m, files)}, nil
}

// componentsOf is the components of plugin API 2 a manifest names, with the SHA-256 and size of their files.
func componentsOf(m *Object, files []File) []Component {
	var out []Component
	for _, part := range WasmParts {
		rel := WasmFile(m, part)
		if rel == "" {
			continue
		}
		for _, f := range files {
			if f.Rel == rel {
				sum := sha256.Sum256(f.Data)
				out = append(out, Component{Part: part, File: rel, SHA256: hex.EncodeToString(sum[:]), Size: int64(len(f.Data))})
				break
			}
		}
	}
	return out
}

// isSHA256 is 64 lowercase hex digits.
func isSHA256(s string) bool {
	if len(s) != 64 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if c := s[i]; !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

func isHash(s string) bool {
	if len(s) != 16 {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}

// Registry is the plugins installed (the plugins folder, GASHO_PLUGINS_DIR) and their checked versions (the cache,
// GASHO_PLUGIN_CACHE). Subscribe hears whenever one is added, removed, gets a new version, or gets or loses an error.
//
// Adding, updating and removing plugins (swap_plugin_folder and remove_plugin_folder of the Rust gasho-hub) come with
// the write side; Scan takes in what they change.
type Registry struct {
	Dir      string
	CacheDir string
	// Quiet: nothing is logged (for the command line).
	Quiet bool

	mu      sync.Mutex
	plugins map[string]Entry
	// components is the components of the versions read, by plugin and SHA-256: their files in the cache. Those of a
	// version before the one in use stay while its copy does (keepVersions), for a gasho-daemon that still asks for it.
	components map[string]map[string]string
	generation uint64
	watchers   map[chan struct{}]struct{}
	// watched is the folders to look at for changes: the plugins folder, and the folders the links point at.
	watched []string
	// fsw is told of changes by the system (fsnotify); nil when it could not be made. It watches single folders: dirs
	// is every folder it watches.
	fsw  *fsnotify.Watcher
	dirs map[string]watchedDir
	// noFsnotify: Start makes no fsw (for a test of what is seen without it).
	noFsnotify bool
	// polls: the folders are looked at every linkPoll instead (stamps).
	polls bool

	scanning sync.Mutex
	// unreadable: the plugins folder could not be read by the last Scan (held by scanning).
	unreadable bool
	again      chan time.Duration
	// asked is when a file missing from the cache last had the folders read again (lost).
	asked time.Time
}

// watchedDir is a folder fsnotify watches: the folder itself, to tell another one put in its place, and whether it was
// added for a folder watched with what is under it.
type watchedDir struct {
	folder    fs.FileInfo
	recursive bool
}

// NewRegistry is the registry of the plugins folder dir, with its cache in cacheDir. Nothing is read until Scan or
// Start.
func NewRegistry(dir, cacheDir string) *Registry {
	return &Registry{
		Dir: dir, CacheDir: cacheDir,
		plugins:    map[string]Entry{},
		components: map[string]map[string]string{},
		watchers:   map[chan struct{}]struct{}{},
		again:      make(chan time.Duration, 1),
		polls:      !watchesFolders,
	}
}

// Generation is how many times what it read changed.
func (r *Registry) Generation() uint64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.generation
}

// Entries is the plugins, by id.
func (r *Registry) Entries() []Entry {
	r.mu.Lock()
	defer r.mu.Unlock()
	out := make([]Entry, 0, len(r.plugins))
	for _, e := range r.plugins {
		out = append(out, e)
	}
	slices.SortFunc(out, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) })
	return out
}

// Get is a plugin, by id.
func (r *Registry) Get(id string) (Entry, bool) {
	r.mu.Lock()
	defer r.mu.Unlock()
	e, ok := r.plugins[id]
	return e, ok
}

// Subscribe gives a channel that gets a value whenever the plugins change (changes close together are one), and
// the function that stops it.
func (r *Registry) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	r.mu.Lock()
	r.watchers[ch] = struct{}{}
	r.mu.Unlock()
	return ch, func() {
		r.mu.Lock()
		delete(r.watchers, ch)
		r.mu.Unlock()
	}
}

// Scan reads every plugin folder again (once at a time; a call meanwhile waits for it and reads again). When the
// plugins folder cannot be read, the plugins read before stay, with their copies, and it is read again later.
func (r *Registry) Scan() {
	r.scanning.Lock()
	defer r.scanning.Unlock()
	r.mu.Lock()
	before := r.plugins
	r.mu.Unlock()
	next, folders, again, made, err := scanOnce(r.Dir, r.CacheDir, before)
	if err != nil {
		if !r.unreadable && !r.Quiet {
			hublog.Warnf("cannot read %s: %v", r.Dir, err)
		}
		r.unreadable = true
		r.later(2 * time.Second)
		return
	}
	r.unreadable = false
	if again {
		r.later(2 * time.Second)
	}
	r.mu.Lock()
	r.watched = append([]string{r.Dir}, folders...)
	// A plugin that is gone (removed) leaves no copies behind.
	for id := range r.plugins {
		if _, ok := next[id]; !ok && IsID(id) {
			_ = os.RemoveAll(filepath.Join(r.CacheDir, id))
			delete(r.components, id)
		}
	}
	for id, e := range next {
		if e.Revision == nil {
			continue
		}
		for _, c := range e.Revision.Components {
			if r.components[id] == nil {
				r.components[id] = map[string]string{}
			}
			r.components[id][c.SHA256] = filepath.Join(e.Revision.Dir, filepath.FromSlash(c.File))
		}
	}
	// A copy made again is a change too: a gasho-daemon that could not get its part from the one before asks for it again
	// only when it is told of the plugins.
	changed := made || len(next) != len(r.plugins)
	for id, e := range next {
		if b, ok := r.plugins[id]; !ok || !b.same(e) {
			changed = true
		}
	}
	r.plugins = next
	if changed {
		r.generation++
		for ch := range r.watchers {
			select {
			case ch <- struct{}{}:
			default:
			}
		}
	}
	r.mu.Unlock()
	if changed && !r.Quiet {
		for _, e := range r.Entries() {
			switch {
			case e.Error != "":
				hublog.Warnf("plugin %s: %s", e.ID, e.Error)
			case e.Revision != nil:
				version, _ := e.Revision.Manifest.Get("version")
				dev := ""
				if e.Dev {
					dev = " [dev]"
				}
				hublog.Logf("plugin %s %v (%s)%s", e.ID, version, e.Revision.Hash, dev)
			}
		}
	}
}

func (r *Registry) later(wait time.Duration) {
	select {
	case r.again <- wait:
	default:
	}
}

// Start reads the folders now, and again whenever they change, until ctx is done.
func (r *Registry) Start(ctx context.Context) {
	_ = sys.MkdirAll(r.Dir)
	if !r.noFsnotify && !r.polls {
		fsw, err := fsnotify.NewWatcher()
		if err != nil {
			hublog.Warnf("cannot watch %s: %v", r.Dir, err)
		}
		r.fsw = fsw
	}
	r.dirs = map[string]watchedDir{}
	// Before the first read: a link pointed elsewhere after it is a change.
	links := r.links()
	r.Scan()
	r.rewatch()
	hublog.Go(func() { r.watch(ctx, links) })
}

// rewatch watches the plugins folder (what is in it, not under it), and the plugins' folders and those the links point
// at, with everything under them. A folder no longer among them is not watched any more. The folder a link's folder is
// in is not watched: on macOS, fsnotify (kqueue) opens every file in a folder it watches, and it may hold any number
// of them. A link's folder made anew is seen by linkPoll. A folder replaced with the one it is in is told by nothing:
// it is not the one watched, and is watched anew. What changed in a folder after it was read and before it was watched
// is told by nothing either: the folders are read once more.
func (r *Registry) rewatch() {
	if r.fsw == nil {
		return
	}
	r.mu.Lock()
	roots := slices.Clone(r.watched)
	r.mu.Unlock()
	want := map[string]watchedDir{}
	for i, root := range roots {
		if i == 0 {
			folder, _ := os.Stat(root)
			want[root] = watchedDir{folder, false}
			continue
		}
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				if folder, err := d.Info(); err == nil {
					want[path] = watchedDir{folder, true}
				}
			}
			return nil
		})
	}
	for dir, now := range r.dirs {
		if w, ok := want[dir]; !ok || !os.SameFile(w.folder, now.folder) {
			_ = r.fsw.Remove(dir)
			delete(r.dirs, dir)
		}
	}
	added := false
	for dir, w := range want {
		if now, ok := r.dirs[dir]; ok {
			now.recursive = now.recursive || w.recursive
			r.dirs[dir] = now
			continue
		}
		if err := r.add(dir); err != nil {
			if !r.Quiet {
				hublog.Warnf("cannot watch %s: %v", dir, err)
			}
			continue
		}
		r.dirs[dir] = w
		added = true
	}
	if added {
		r.later(settle)
	}
}

// add has fsnotify watch a folder it does not watch. It is added twice: after a folder is renamed, fsnotify on macOS
// (kqueue) still watches its files under their old names, and takes them for those of the folder now in its place.
// Remove makes it forget them.
func (r *Registry) add(dir string) error {
	if err := r.fsw.Add(dir); err != nil {
		return err
	}
	_ = r.fsw.Remove(dir)
	return r.fsw.Add(dir)
}

// added watches a folder made under one watched with what is under it, and what was made in it meanwhile.
func (r *Registry) added(path string) {
	parent, ok := r.dirs[filepath.Dir(path)]
	if !ok || !parent.recursive {
		return
	}
	_ = filepath.WalkDir(path, func(p string, d fs.DirEntry, err error) error {
		if err != nil || !d.IsDir() {
			return nil
		}
		if _, ok := r.dirs[p]; ok {
			return nil
		}
		if folder, err := d.Info(); err == nil && r.add(p) == nil {
			r.dirs[p] = watchedDir{folder, true}
		}
		return nil
	})
}

// gone forgets a folder taken away or renamed, with those under it, so that rewatch watches the ones made in their
// place: fsnotify stops watching the folder itself, but not those under one that is renamed.
func (r *Registry) gone(path string) {
	for dir := range r.dirs {
		if dir == path || strings.HasPrefix(dir, path+string(filepath.Separator)) {
			_ = r.fsw.Remove(dir)
			delete(r.dirs, dir)
		}
	}
}

// link is where a link in the plugins folder points, and the folder there: nil when there is none.
type link struct {
	to     string
	folder fs.FileInfo
}

func (l link) same(o link) bool {
	if l.to != o.to || l.folder == nil || o.folder == nil {
		return l.to == o.to && l.folder == nil && o.folder == nil
	}
	return os.SameFile(l.folder, o.folder)
}

// links is the links in the plugins folder, by name.
func (r *Registry) links() map[string]link {
	entries, err := os.ReadDir(r.Dir)
	if err != nil {
		return nil
	}
	out := map[string]link{}
	for _, e := range entries {
		path := filepath.Join(r.Dir, e.Name())
		if sys.IsLink(path) {
			if to, err := os.Readlink(path); err == nil {
				folder, _ := os.Stat(path)
				out[e.Name()] = link{to, folder}
			}
		}
	}
	return out
}

// stamp is what tells that a file or a folder is another than before.
type stamp struct {
	size int64
	at   int64
	mode fs.FileMode
}

// stamps is what is in the plugins folder and the folders its links point at, for a system whose folders are not
// watched (watchesFolders).
func (r *Registry) stamps() map[string]stamp {
	r.mu.Lock()
	roots := slices.Clone(r.watched)
	r.mu.Unlock()
	out := map[string]stamp{}
	for _, root := range roots {
		_ = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
			if err != nil {
				return nil
			}
			if st, err := d.Info(); err == nil {
				s := stamp{st.Size(), st.ModTime().UnixNano(), st.Mode()}
				if d.IsDir() {
					// What is in it is told by itself.
					s.size, s.at = 0, 0
				}
				out[path] = s
			}
			return nil
		})
	}
	return out
}

// watch reads the folders again once their changes stop for a while (settle), when a scan asked for it, or when a
// link in the plugins folder, or the folder it points at, is not the one in links, those of the last read (linkPoll).
func (r *Registry) watch(ctx context.Context, links map[string]link) {
	var events <-chan fsnotify.Event
	var errs <-chan error
	if r.fsw != nil {
		defer r.fsw.Close()
		events, errs = r.fsw.Events, r.fsw.Errors
	}
	var files map[string]stamp
	poll := time.NewTicker(linkPoll)
	defer poll.Stop()
	var timer *time.Timer
	var fire <-chan time.Time
	wait := func(d time.Duration) {
		if timer == nil {
			timer = time.NewTimer(d)
		} else {
			timer.Reset(d)
		}
		fire = timer.C
	}
	for {
		select {
		case <-ctx.Done():
			return
		case e, ok := <-events:
			if !ok {
				events = nil
				continue
			}
			if e.Has(fsnotify.Remove) || e.Has(fsnotify.Rename) {
				r.gone(e.Name)
			}
			if e.Has(fsnotify.Create) {
				if st, err := os.Stat(e.Name); err == nil && st.IsDir() {
					r.added(e.Name)
				}
			}
			wait(settle)
		case err, ok := <-errs:
			if !ok {
				errs = nil
				continue
			}
			if !r.Quiet {
				hublog.Warnf("watching plugins: %v", err)
			}
			wait(settle)
		case d := <-r.again:
			wait(d)
		case <-poll.C:
			if now := r.links(); !maps.EqualFunc(now, links, link.same) {
				links = now
				wait(settle)
			}
			if r.polls && fire == nil {
				if now := r.stamps(); !maps.Equal(now, files) {
					files = now
					wait(settle)
				}
			}
		case <-fire:
			fire = nil
			// Before the read, as in Start.
			links = r.links()
			if r.polls {
				files = r.stamps()
			}
			r.Scan()
			r.rewatch()
		}
	}
}

// lost has the folders read again, for the copy to be made again (keep), when file, which is not in the cache, is one of
// the version of the plugin id in use: the cache may be emptied while the Gasho server runs.
func (r *Registry) lost(id, file string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	v := r.plugins[id].Revision
	if v == nil {
		return
	}
	rel, ok := strings.CutPrefix(file, v.Dir+string(filepath.Separator))
	if !ok || !v.files[filepath.ToSlash(rel)] || time.Since(r.asked) < askAgain {
		return
	}
	r.asked = time.Now()
	r.later(settle)
}

// FilePath is a file of a version of a plugin, to serve: false when there is no such file (one of the version in use is
// there again soon: lost).
func (r *Registry) FilePath(id, hash, rel string) (string, bool) {
	if !IsID(id) || !isHash(hash) {
		return "", false
	}
	safe, ok := SafeRelative(rel)
	if !ok {
		return "", false
	}
	file := filepath.Join(r.CacheDir, id, hash, filepath.FromSlash(safe))
	st, err := os.Stat(file)
	if err != nil || !st.Mode().IsRegular() {
		r.lost(id, file)
		return "", false
	}
	return file, true
}

// ComponentPath is the file of a component of a plugin (plugin API 2), by its SHA-256, to serve: false when the plugin
// has no such component (one of another plugin's, or of a version whose copy is gone; that of the version in use is there
// again soon: lost).
func (r *Registry) ComponentPath(id, sha256 string) (string, bool) {
	if !IsID(id) || !isSHA256(sha256) {
		return "", false
	}
	r.mu.Lock()
	file, ok := r.components[id][sha256]
	r.mu.Unlock()
	if !ok {
		return "", false
	}
	st, err := os.Stat(file)
	if err != nil || !st.Mode().IsRegular() {
		r.lost(id, file)
		return "", false
	}
	return file, true
}

// DaemonCode is the daemon part of a version of a plugin (still in the cache), for gasho-daemon.
func (r *Registry) DaemonCode(id, hash string) (string, bool) {
	var manifest any
	if e, ok := r.Get(id); ok && e.Revision != nil && e.Revision.Hash == hash {
		manifest = e.Revision.Manifest
	} else {
		file, ok := r.FilePath(id, hash, "gasho-plugin.json")
		if !ok {
			return "", false
		}
		data, err := os.ReadFile(file)
		if err != nil {
			return "", false
		}
		if manifest, err = Decode(data); err != nil {
			return "", false
		}
	}
	daemon, _ := get(manifest, "daemon")
	js, _ := get(daemon, "js")
	rel, ok := asString(js)
	if !ok {
		return "", false
	}
	file, ok := r.FilePath(id, hash, rel)
	if !ok {
		return "", false
	}
	data, err := os.ReadFile(file)
	if err != nil {
		return "", false
	}
	return string(data), true
}

// scanOnce reads the folders: the plugins, the folders to watch, whether a build is to be waited for, and whether a copy
// was made in the cache; an error when the plugins folder is there but cannot be read.
func scanOnce(dir, cacheDir string, before map[string]Entry) (map[string]Entry, []string, bool, bool, error) {
	var names []string
	list, err := os.ReadDir(dir)
	if errors.Is(err, fs.ErrNotExist) {
		// Windows says the same of what is there and is no folder.
		if _, there := os.Lstat(dir); there != nil {
			err = nil
		}
	}
	if err != nil {
		return nil, nil, false, false, err
	}
	for _, d := range list {
		if !strings.HasPrefix(d.Name(), ".") {
			names = append(names, d.Name())
		}
	}
	slices.Sort(names)
	next := map[string]Entry{}
	var folders []string
	again, made := false, false
	for _, name := range names {
		folder := filepath.Join(dir, name)
		dev := sys.IsLink(folder)
		real, err := sys.RealPath(folder)
		if err == nil {
			real, err = filepath.Abs(real)
		}
		if err != nil {
			// A broken link: shown, so that it can be removed. Its folder, once made, is seen by linkPoll.
			next[name] = Entry{ID: name, Dev: true, Error: "リンク先のフォルダーがありません。"}
			continue
		}
		if st, err := os.Stat(real); err != nil || !st.IsDir() {
			continue
		}
		if dev {
			folders = append(folders, real)
		} else {
			folders = append(folders, folder)
		}
		prior, hadPrior := before[name]
		// A plugin being developed, in the middle of a build: the version in use stays, and the end of the build is
		// awaited.
		if dev && hadPrior && Building(real) {
			next[name] = prior
			again = true
			continue
		}
		read, err := ReadPluginFolder(real, name)
		if err != nil {
			// The version in use stays, with the error of the newer files.
			if hadPrior && prior.Revision != nil {
				next[name] = Entry{ID: name, Dev: dev, Revision: prior.Revision, Error: "新しい版に問題があります：" + err.Error()}
			} else {
				next[name] = Entry{ID: name, Dev: dev, Error: err.Error()}
			}
			continue
		}
		if !IsID(name) {
			continue
		}
		kept, wrote, err := keep(cacheDir, name, read.Hash, read.Files)
		if err != nil {
			var revision *Revision
			if hadPrior {
				revision = prior.Revision
			}
			next[name] = Entry{ID: name, Dev: dev, Revision: revision, Error: "プラグインを用意できません：" + err.Error()}
			continue
		}
		made = made || wrote
		names := make(map[string]bool, len(read.Files))
		for _, f := range read.Files {
			names[f.Rel] = true
		}
		next[name] = Entry{ID: name, Dev: dev, Revision: &Revision{Hash: read.Hash, Manifest: read.Manifest, Dir: kept, Components: read.Components, files: names}}
	}
	return next, folders, again, made, nil
}

// whole says whether dir holds files, each of its size.
func whole(dir string, files []File) bool {
	if st, err := os.Stat(dir); err != nil || !st.IsDir() {
		return false
	}
	for _, f := range files {
		st, err := os.Stat(filepath.Join(dir, filepath.FromSlash(f.Rel)))
		if err != nil || !st.Mode().IsRegular() || st.Size() != int64(len(f.Data)) {
			return false
		}
	}
	return true
}

// keep copies a version into the cache, unless its copy is there and whole, and drops the oldest ones beyond
// keepVersions. The copy, and whether it was made now.
func keep(cacheDir, id, hash string, files []File) (string, bool, error) {
	base := filepath.Join(cacheDir, id)
	dir := filepath.Join(base, hash)
	made := !whole(dir, files)
	if made {
		tmp := filepath.Join(base, fmt.Sprintf(".%s-%d-%d", hash, os.Getpid(), auth.NowMs()))
		written := func() error {
			for _, f := range files {
				file := filepath.Join(tmp, filepath.FromSlash(f.Rel))
				if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
					return err
				}
				if err := os.WriteFile(file, f.Data, 0o644); err != nil {
					return err
				}
			}
			if len(files) == 0 {
				if err := os.MkdirAll(tmp, 0o755); err != nil {
					return err
				}
			}
			// A copy that is not whole is moved away first: a folder is not renamed onto one that holds files.
			old := tmp + "-old"
			if sys.Rename(dir, old) == nil {
				defer os.RemoveAll(old)
			}
			return sys.Rename(tmp, dir)
		}()
		if written != nil {
			_ = os.RemoveAll(tmp)
			// Another gasho-hub may have made it meanwhile.
			if !whole(dir, files) {
				return "", false, written
			}
		}
	}
	now := time.Now()
	_ = os.Chtimes(dir, now, now)
	list, err := os.ReadDir(base)
	if err != nil {
		return "", false, err
	}
	type version struct {
		name string
		at   float64
	}
	var versions []version
	for _, d := range list {
		if !isHash(d.Name()) {
			continue
		}
		at := 0.0
		if st, err := os.Stat(filepath.Join(base, d.Name())); err == nil {
			at = mtimeMs(st)
		}
		versions = append(versions, version{d.Name(), at})
	}
	slices.SortStableFunc(versions, func(a, b version) int { return cmp.Compare(b.at, a.at) })
	for i, v := range versions {
		if i >= keepVersions && v.name != hash {
			_ = os.RemoveAll(filepath.Join(base, v.name))
		}
	}
	return dir, made, nil
}
