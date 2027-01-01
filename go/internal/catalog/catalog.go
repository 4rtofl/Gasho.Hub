// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package catalog is the catalog of plugins: catalog.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy 3cbef57) and
// src/catalog.rs of the Rust one. It is catalog.json of the release "catalog" of GashoPlugins (GASHO_PLUGIN_REPO),
// read with gh (GASHO_GH_BIN), logged in on the Gasho server's machine.
//
// The relay shows the catalog (snapshot.catalog, plugin.catalog) and reads it again (at the start, every 6 hours, and
// when a browser asks). A plugin is added or updated from it with Find (its entry) and Fetch (its release file,
// checked against the entry); package plugins installs what Fetch gives (install_release of the Rust gasho-hub, which
// needs the plugins' checks).
package catalog

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf16"
	"unicode/utf8"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// DefaultPluginRepo is the repository of the catalog when GASHO_PLUGIN_REPO is not set.
const DefaultPluginRepo = "4rtofl/GashoPlugins"

const catalogRelease = "catalog"

// MaxAgeMs is CATALOG_MAX_AGE_MS: a browser's plugin.catalog.get reads the catalog again when it was read longer ago
// than this; it is read every ReadEvery anyway.
const MaxAgeMs int64 = 10 * 60_000

// ReadEvery is how often the timer reads the catalog again (timers.rs's catalog timer).
const ReadEvery = 6 * time.Hour

const (
	retryAfterMs    int64 = 60_000
	catalogTimeout        = 30 * time.Second
	catalogMaxBytes int64 = 1024 * 1024
	// MaxDownloadBytes is a plugin's file, at most (unpacked, it may hold 20 MB).
	MaxDownloadBytes int64 = 20*1024*1024 + 1024*1024
	maxPlugins             = 500
	// DownloadTimeout is how long a plugin's file may take to download.
	DownloadTimeout = 120 * time.Second
	maxGenres       = 50
)

// ReleaseNotFound is what GhProblem says of a release that is not there.
const ReleaseNotFound = "リリースが見つかりません。"

// RepoFromEnv is GASHO_PLUGIN_REPO, or DefaultPluginRepo when it is unset or empty (src/serve.rs).
func RepoFromEnv() string {
	if r := os.Getenv("GASHO_PLUGIN_REPO"); r != "" {
		return r
	}
	return DefaultPluginRepo
}

// GhFromEnv is GASHO_GH_BIN, or "gh" when it is unset or empty (src/serve.rs).
func GhFromEnv() string {
	if g := os.Getenv("GASHO_GH_BIN"); g != "" {
		return g
	}
	return "gh"
}

func isRepo(s string) bool {
	ok := func(p string) bool {
		if p == "" {
			return false
		}
		for i := 0; i < len(p); i++ {
			c := p[i]
			if !isAlnum(c) && c != '_' && c != '.' && c != '-' {
				return false
			}
		}
		return true
	}
	a, b, found := strings.Cut(s, "/")
	return found && ok(a) && ok(b)
}

func isAlnum(c byte) bool {
	return c >= '0' && c <= '9' || c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

func isDigits(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// IsID is `^[a-z][a-z0-9-]{1,31}$`: a plugin's id, and a genre's.
func IsID(s string) bool {
	if len(s) < 2 || len(s) > 32 || s[0] < 'a' || s[0] > 'z' {
		return false
	}
	for i := 1; i < len(s); i++ {
		c := s[i]
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || c == '-') {
			return false
		}
	}
	return true
}

// IsVersion is `^\d+\.\d+\.\d+(?:[-+][0-9A-Za-z.-]+)?$`.
func IsVersion(s string) bool {
	core, rest, hasRest := s, "", false
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		core, rest, hasRest = s[:i], s[i+1:], true
	}
	parts := strings.Split(core, ".")
	if len(parts) != 3 {
		return false
	}
	for _, p := range parts {
		if p == "" || !isDigits(p) {
			return false
		}
	}
	if !hasRest {
		return true
	}
	if rest == "" {
		return false
	}
	for i := 0; i < len(rest); i++ {
		c := rest[i]
		if !isAlnum(c) && c != '.' && c != '-' {
			return false
		}
	}
	return true
}

// ---- gh ----

// GhError is how gh failed: what Node's execFile would have said.
type GhError struct {
	// NotFound: gh is not there. TimedOut: it did not end in time. Otherwise Message and Stderr say how it failed.
	NotFound bool
	TimedOut bool
	Message  string
	Stderr   string
}

func (e *GhError) Error() string { return GhProblem(e) }

// gh runs bin with args, never asking anything.
func gh(ctx context.Context, bin string, args []string, timeout time.Duration) *GhError {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	cmd := exec.CommandContext(ctx, bin, args...)
	cmd.Env = append(os.Environ(), "GH_PROMPT_DISABLED=1", "GH_NO_UPDATE_NOTIFIER=1", "NO_COLOR=1")
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	if err == nil {
		return nil
	}
	if ctx.Err() != nil {
		return &GhError{TimedOut: true}
	}
	var exit *exec.ExitError
	if !errors.As(err, &exit) {
		if errors.Is(err, exec.ErrNotFound) || errors.Is(err, fs.ErrNotExist) {
			return &GhError{NotFound: true}
		}
		return &GhError{Message: err.Error()}
	}
	said := strings.ToValidUTF8(stderr.String(), "�")
	command := strings.Join(append([]string{bin}, args...), " ")
	return &GhError{Message: fmt.Sprintf("Command failed: %s\n%s", command, said), Stderr: said}
}

// GhProblem is what went wrong with gh, in words for the plugins screen.
func GhProblem(e *GhError) string {
	switch {
	case e.NotFound:
		return "gh が見つかりません。Gasho サーバーのマシンに GitHub CLI を入れて、ログインしてください（GASHO_GH_BIN）。"
	case e.TimedOut:
		return "gh が時間内に終わりませんでした。"
	}
	said := strings.TrimSpace(e.Stderr)
	if said == "" {
		said = e.Message
	}
	lower := strings.ToLower(said)
	if strings.Contains(lower, "release not found") {
		return ReleaseNotFound
	}
	for _, s := range []string{"no asset to download", "no assets to download", "no asset match", "no assets match"} {
		if strings.Contains(lower, s) {
			return "リリースにファイルがありません。"
		}
	}
	if strings.Contains(lower, "gh auth login") || strings.Contains(lower, "not logged in") || strings.Contains(lower, "authentication") {
		return "Gasho サーバーのマシンの gh が GitHub にログインしていません（gh auth login）。"
	}
	lines := strings.Split(said, "\n")
	for i := len(lines) - 1; i >= 0; i-- {
		if lines[i] != "" {
			return takeChars(lines[i], 300)
		}
	}
	return "gh が失敗しました。"
}

// mkdtemp makes a folder of its own under the temporary folder, as mkdtemp makes it ("<prefix>XXXXXX").
func mkdtemp(prefix string) (string, error) {
	const chars = "ABCDEFGHIJKLMNOPQRSTUVWXYZabcdefghijklmnopqrstuvwxyz0123456789"
	for range 100 {
		b := make([]byte, 6)
		_, _ = rand.Read(b)
		for i := range b {
			b[i] = chars[int(b[i])%len(chars)]
		}
		dir := filepath.Join(os.TempDir(), prefix+string(b))
		err := os.Mkdir(dir, 0o700)
		if err == nil {
			return dir, nil
		}
		if !errors.Is(err, fs.ErrExist) {
			return "", err
		}
	}
	return "", errors.New("cannot make a temporary folder")
}

// Download fetches one file of a release of repo, to memory, with gh (bin). The error is said for the plugins
// screen.
func Download(ctx context.Context, bin, repo, release, file string, timeout time.Duration, maxBytes int64) ([]byte, error) {
	dir, err := mkdtemp("gasho-catalog-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	out := filepath.Join(dir, "download")
	args := []string{"release", "download", release, "--repo", repo, "--pattern", file, "--output", out}
	if e := gh(ctx, bin, args, timeout); e != nil {
		return nil, errors.New(GhProblem(e))
	}
	st, err := os.Stat(out)
	if err != nil || !st.Mode().IsRegular() {
		return nil, fmt.Errorf("リリース %s に %s がありません。", release, file)
	}
	if st.Size() > maxBytes {
		return nil, fmt.Errorf("%s が大きすぎます。", file)
	}
	return os.ReadFile(out)
}

// ---- catalog.json ----

// Entry is one plugin of the catalog, checked.
type Entry struct {
	ID          string   `json:"id"`
	Name        string   `json:"name"`
	Version     string   `json:"version"`
	API         string   `json:"api"`
	Daemon      bool     `json:"daemon"`
	Release     string   `json:"release"`
	File        string   `json:"file"`
	SHA256      string   `json:"sha256"`
	Size        int64    `json:"size"`
	Description string   `json:"description,omitempty"`
	Genre       string   `json:"genre,omitempty"`
	Permissions []string `json:"permissions,omitempty"`
	// Wasm is its parts of plugin API 2 (gasho-plugin.json `wasm`), for the screen to show before it is installed: nil
	// for a plugin of 1.x alone.
	Wasm *EntryWasm `json:"wasm,omitempty"`
}

// EntryWasm is what the catalog says of a plugin's parts of plugin API 2: the API they are built for, their
// permissions (process) and the commands process may run.
type EntryWasm struct {
	API         string   `json:"api"`
	Permissions []string `json:"permissions,omitempty"`
	Commands    []string `json:"commands,omitempty"`
}

// Genre is a genre of the catalog.
type Genre struct {
	ID   string `json:"id"`
	Name string `json:"name"`
}

// Parsed is what a catalog.json gives: its plugins (sorted by id), its genres (in its order), the time it says it
// was made, and what was left out of it.
type Parsed struct {
	Plugins   []Entry
	Genres    []Genre
	UpdatedAt string
	Skipped   []string
}

func utf16Len(s string) int { return len(utf16.Encode([]rune(s))) }

func takeChars(s string, n int) string {
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n])
}

// shown is a value as String(v) of JavaScript says it in a message, as the Rust gasho-hub writes it.
func shown(v any, present bool) string {
	if !present {
		return "undefined"
	}
	switch x := v.(type) {
	case string:
		return x
	case nil:
		return "null"
	case []any:
		return ""
	case map[string]any:
		return "[object Object]"
	case json.Number:
		return x.String()
	case bool:
		return strconv.FormatBool(x)
	}
	return fmt.Sprint(v)
}

// jsonText is a value as serde_json's to_string writes it, for a value that is not a string.
func jsonText(v any) string {
	b, _ := json.Marshal(v)
	return string(b)
}

func text(p map[string]any, key string) (string, bool) {
	s, ok := p[key].(string)
	return s, ok
}

func entryOf(v any) (Entry, error) {
	p, ok := v.(map[string]any)
	if !ok {
		return Entry{}, errors.New("an entry that is not an object")
	}
	id, ok := text(p, "id")
	if !ok || !IsID(id) {
		raw, present := p["id"]
		return Entry{}, fmt.Errorf("a bad id (%s)", takeChars(shown(raw, present), 40))
	}
	name, ok := text(p, "name")
	if !ok || strings.TrimSpace(name) == "" || utf16Len(name) > 40 {
		return Entry{}, fmt.Errorf("%s: a bad name", id)
	}
	version, ok := text(p, "version")
	if !ok || !IsVersion(version) {
		return Entry{}, fmt.Errorf("%s: a bad version", id)
	}
	api, _ := text(p, "api")
	x, y, found := strings.Cut(api, ".")
	if !found || x == "" || y == "" || !isDigits(x+y) {
		return Entry{}, fmt.Errorf("%s: a bad api", id)
	}
	release := fmt.Sprintf("%s-v%s", id, version)
	file := fmt.Sprintf("%s-%s.tgz", id, version)
	if r, _ := text(p, "release"); r != release || func() bool { f, _ := text(p, "file"); return f != file }() {
		return Entry{}, fmt.Errorf("%s: a release or file not named after its version", id)
	}
	sha, _ := text(p, "sha256")
	if len(sha) != 64 || strings.Trim(sha, "0123456789abcdef") != "" {
		return Entry{}, fmt.Errorf("%s: a bad sha256", id)
	}
	n, isNumber := p["size"].(json.Number)
	size, err := n.Float64()
	if !isNumber || err != nil || size != math.Trunc(size) || size <= 0 || size > float64(MaxDownloadBytes) {
		return Entry{}, fmt.Errorf("%s: a bad size", id)
	}
	daemon, _ := p["daemon"].(bool)
	e := Entry{
		ID: id, Name: strings.TrimSpace(name), Version: version, API: api, Daemon: daemon,
		Release: release, File: file, SHA256: sha, Size: int64(size),
	}
	if d, ok := text(p, "description"); ok {
		e.Description = takeChars(strings.TrimSpace(d), 300)
	}
	if g, ok := text(p, "genre"); ok && IsID(g) {
		e.Genre = g
	}
	e.Permissions = names(p["permissions"], 40)
	if w, ok := p["wasm"].(map[string]any); ok {
		api, _ := text(w, "api")
		x, y, found := strings.Cut(api, ".")
		if found && x != "" && y != "" && isDigits(x+y) {
			e.Wasm = &EntryWasm{API: api, Permissions: names(w["permissions"], 40), Commands: names(w["commands"], 64)}
		}
	}
	return e, nil
}

// names is the strings of a list (each once, of up to max characters); nil for none.
func names(v any, max int) []string {
	list, _ := v.([]any)
	var out []string
	for _, x := range list {
		s, ok := x.(string)
		if ok && s != "" && utf16Len(s) <= max && !slices.Contains(out, s) {
			out = append(out, s)
		}
	}
	return out
}

// Parse reads catalog.json: its plugins, its genres, and what was left out (Parsed). It fails when it is not
// JSON, or not of the form of a catalog.
func Parse(data []byte) (Parsed, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber()
	var raw any
	if err := dec.Decode(&raw); err != nil || dec.More() {
		return Parsed{}, errors.New("catalog.json を JSON として読めません。")
	}
	return ParseValue(raw)
}

// ParseValue is Parse of a catalog.json already read (with numbers as json.Number).
func ParseValue(raw any) (Parsed, error) {
	obj, _ := raw.(map[string]any)
	list, ok := obj["plugins"].([]any)
	if !ok {
		return Parsed{}, errors.New("catalog.json の形が正しくありません。")
	}
	var out Parsed
	for i, p := range list {
		if i == maxPlugins {
			break
		}
		e, err := entryOf(p)
		if err != nil {
			out.Skipped = append(out.Skipped, err.Error())
			continue
		}
		if !slices.ContainsFunc(out.Plugins, func(x Entry) bool { return x.ID == e.ID }) {
			out.Plugins = append(out.Plugins, e)
		}
	}
	slices.SortStableFunc(out.Plugins, func(a, b Entry) int { return strings.Compare(a.ID, b.ID) })
	if gs, ok := obj["genres"].([]any); ok {
		for i, g := range gs {
			if i == maxGenres {
				break
			}
			gm, isObject := g.(map[string]any)
			id, isText := gm["id"].(string)
			if !isObject || !isText || !IsID(id) {
				var s string
				switch {
				case isObject:
					raw, present := gm["id"]
					switch x := raw.(type) {
					case string:
						s = x
					default:
						if present {
							s = jsonText(x)
						} else {
							s = "undefined"
						}
					}
				default:
					if x, ok := g.(string); ok {
						s = x
					} else {
						s = jsonText(g)
					}
				}
				out.Skipped = append(out.Skipped, fmt.Sprintf("a bad genre (%s)", takeChars(s, 40)))
				continue
			}
			name, ok := gm["name"].(string)
			if !ok || strings.TrimSpace(name) == "" || utf16Len(name) > 40 {
				out.Skipped = append(out.Skipped, fmt.Sprintf("genre %s: a bad name", id))
				continue
			}
			if !slices.ContainsFunc(out.Genres, func(x Genre) bool { return x.ID == id }) {
				out.Genres = append(out.Genres, Genre{ID: id, Name: strings.TrimSpace(name)})
			}
		}
	}
	if u, ok := obj["updatedAt"].(string); ok && u != "" {
		out.UpdatedAt = takeChars(u, 40)
	}
	return out, nil
}

// ---- the source ----

// State is the catalog as browsers get it (snapshot.catalog, plugin.catalog).
type State struct {
	Repo      string  `json:"repo"`
	CheckedAt int64   `json:"checkedAt,omitempty"`
	UpdatedAt string  `json:"updatedAt,omitempty"`
	Plugins   []Entry `json:"plugins"`
	Genres    []Genre `json:"genres,omitempty"`
	Loading   bool    `json:"loading,omitempty"`
	Error     string  `json:"error,omitempty"`
}

// Source is the catalog as last read. Subscribe hears whenever it is read again, starts being read, or fails to be.
type Source struct {
	repo string
	gh   string

	mu       sync.Mutex
	state    State
	triedAt  int64
	watchers map[chan struct{}]struct{}

	// reading is held while the catalog is read; a reading asked for meanwhile waits for it instead.
	reading chan struct{}
}

// New is the catalog of repo (owner/name), read with gh (the program bin).
func New(repo, bin string) *Source {
	s := &Source{
		repo:     repo,
		gh:       bin,
		state:    State{Repo: repo, Plugins: []Entry{}},
		watchers: map[chan struct{}]struct{}{},
		reading:  make(chan struct{}, 1),
	}
	if !isRepo(repo) {
		s.state.Error = fmt.Sprintf("GASHO_PLUGIN_REPO（%s）は owner/name の形で書いてください。", repo)
	}
	return s
}

// FromEnv is New with GASHO_PLUGIN_REPO and GASHO_GH_BIN.
func FromEnv() *Source { return New(RepoFromEnv(), GhFromEnv()) }

// Repo is the repository the catalog is read from.
func (s *Source) Repo() string { return s.repo }

// Gh is the gh the catalog is read with.
func (s *Source) Gh() string { return s.gh }

// State is the catalog as last read.
func (s *Source) State() State {
	s.mu.Lock()
	defer s.mu.Unlock()
	st := s.state
	st.Plugins = slices.Clone(st.Plugins)
	st.Genres = slices.Clone(st.Genres)
	return st
}

// Get is the catalog as last read, in JSON: snapshot.catalog.
func (s *Source) Get() json.RawMessage {
	b, err := json.Marshal(s.State())
	if err != nil {
		panic(err) // A State always marshals.
	}
	return b
}

// Find is a plugin of the catalog as last read.
func (s *Source) Find(id string) (Entry, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	i := slices.IndexFunc(s.state.Plugins, func(e Entry) bool { return e.ID == id })
	if i < 0 {
		return Entry{}, false
	}
	return s.state.Plugins[i], true
}

// Fetch is a plugin's release file, checked against its entry in the catalog: its size and SHA-256. The error is said
// for the plugins screen.
func (s *Source) Fetch(ctx context.Context, e Entry) ([]byte, error) {
	data, err := Download(ctx, s.gh, s.repo, e.Release, e.File, DownloadTimeout, MaxDownloadBytes)
	if err != nil {
		if err.Error() == ReleaseNotFound {
			return nil, fmt.Errorf("リリース %s が見つかりません。カタログを読み直してください。", e.Release)
		}
		return nil, err
	}
	sum := sha256.Sum256(data)
	if int64(len(data)) != e.Size || hex.EncodeToString(sum[:]) != e.SHA256 {
		return nil, fmt.Errorf("%s がカタログと合いません（大きさか SHA-256 が違います）。", e.File)
	}
	return data, nil
}

// Subscribe gives a channel that gets a value whenever the catalog changes (changes close together are one), and
// the function that stops it.
func (s *Source) Subscribe() (<-chan struct{}, func()) {
	ch := make(chan struct{}, 1)
	s.mu.Lock()
	s.watchers[ch] = struct{}{}
	s.mu.Unlock()
	return ch, func() {
		s.mu.Lock()
		delete(s.watchers, ch)
		s.mu.Unlock()
	}
}

func (s *Source) set(next State) {
	s.mu.Lock()
	s.state = next
	for ch := range s.watchers {
		select {
		case ch <- struct{}{}:
		default:
		}
	}
	s.mu.Unlock()
}

// Start reads the catalog now, in its own goroutine; the timer reads it again every ReadEvery.
func (s *Source) Start(ctx context.Context) {
	hublog.Go(func() { s.Read(ctx, 0) })
}

// Read reads the catalog again, unless it was read less than maxAgeMs ago (or, after a failure, tried less than a
// minute ago); a reading under way is waited for instead.
func (s *Source) Read(ctx context.Context, maxAgeMs int64) {
	select {
	case s.reading <- struct{}{}:
	default:
		// Joins the reading under way.
		select {
		case s.reading <- struct{}{}:
			<-s.reading
		case <-ctx.Done():
		}
		return
	}
	defer func() { <-s.reading }()
	if !isRepo(s.repo) {
		return
	}
	now := auth.NowMs()
	s.mu.Lock()
	wait := maxAgeMs
	if s.state.Error != "" {
		wait = min(maxAgeMs, retryAfterMs)
	}
	if wait > 0 && now-s.triedAt < wait {
		s.mu.Unlock()
		return
	}
	s.triedAt = now
	s.mu.Unlock()

	loading := s.State()
	loading.Loading = true
	s.set(loading)
	next, err := s.fetchCatalog(ctx)
	if err != nil {
		said := err.Error()
		if said == ReleaseNotFound {
			said = fmt.Sprintf("%s にカタログ（リリース catalog）がまだありません。", s.repo)
		}
		hublog.Warnf("cannot read the plugin catalog of %s: %s", s.repo, said)
		next = s.State()
		next.Loading = false
		next.Error = said
	}
	s.set(next)
}

func (s *Source) fetchCatalog(ctx context.Context) (State, error) {
	data, err := Download(ctx, s.gh, s.repo, catalogRelease, "catalog.json", catalogTimeout, catalogMaxBytes)
	if err != nil {
		return State{}, err
	}
	parsed, err := Parse(data)
	if err != nil {
		return State{}, err
	}
	if len(parsed.Skipped) > 0 {
		hublog.Warnf("plugin catalog of %s: left out %s", s.repo, strings.Join(parsed.Skipped, "; "))
	}
	plugins := parsed.Plugins
	if plugins == nil {
		plugins = []Entry{}
	}
	return State{Repo: s.repo, CheckedAt: auth.NowMs(), UpdatedAt: parsed.UpdatedAt, Plugins: plugins, Genres: parsed.Genres}, nil
}
