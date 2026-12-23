// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package selfupdate updates the Gasho server from Gasho (hub.update): src/self_update.rs of the Rust gasho-hub, as
// gasho-daemon updates itself and as the TypeScript gasho-hub did (self-update.ts and launcher.ts of
// 4rtofl/Gasho.Legacy 3cbef57). Each version is installed in a folder of its own (install.Layout) and the service runs
// the one `current` links to. An update installs the new version beside the running one (from the releases, package
// release, or as it is when it is there already: that is how Gasho goes back to the version before, the TypeScript one
// too); runs it once to see that it starts and says its version; checks that it opens (migrating) a copy of
// the database (`check-db`); holds new commands and waits for those under way (their answers would be lost); copies
// the database aside (hub.db.before-<version>); writes the trial and switches `current`; and ends with UpdateExitCode,
// for the service manager (systemd: Restart=on-failure, launchd: KeepAlive) to start the new version. Until the switch
// nothing changes, so a failed update leaves the running version as it was.
//
// The new version is on trial until it has been up for a while and its checks passed (Confirm). One that ends before
// that is taken back at its next start, which it makes itself (StartOnTrial): `current` goes back to the version
// before, and it ends for the service to start that one. A Go (or Rust) version does this itself, before anything
// else; a TypeScript version has its launcher do it. Why a version on trial ended goes to last-error.json
// (RecordFailure), for the version before to show.
//
// The files (update.json, trial.json, rollback.json, last-error.json), the folders and the link are those of the
// TypeScript and the Rust gasho-hub: each goes back to the others, and each takes the others' trial.
package selfupdate

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"
	"unicode/utf16"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/release"
	"github.com/4rtofl/Gasho.Hub/go/internal/webrelease"
)

const (
	// UpdateExitCode is how the Gasho server ends to be started again as another version (EX_TEMPFAIL: the service
	// manager restarts it).
	UpdateExitCode = 75
	checkTimeout   = 60 * time.Second
	// exitDelay: after the switch, time for the last step to reach the browsers before the process ends.
	exitDelay = 500 * time.Millisecond
	// TrialMs is how long a version started by an update is on trial (GASHO_HUB_PROBATION_MS).
	TrialMs int64 = 60_000
	// TrialMaxMs is the longest trial.
	TrialMaxMs int64 = 3_600_000
	// Drain is how long an update waits for the commands under way, before it gives up and changes nothing.
	Drain     = 120 * time.Second
	DrainPoll = 500 * time.Millisecond
	// rollbackShownMs is how long a version that went back by itself is told about.
	rollbackShownMs int64 = 7 * 24 * 3_600_000
	// EndedUnconfirmed is why a version on trial ended, when it did not record it (it was killed, or ended without
	// saying why).
	EndedUnconfirmed = "起動したあと、確かめが済む前に止まりました。"
	// Holding is why new commands are refused while an update waits for those under way.
	Holding = relay.Updating
)

// NowMs is the time in milliseconds.
func NowMs() int64 { return auth.NowMs() }

// TrialMsOf is how long a version started by an update is on trial: GASHO_HUB_PROBATION_MS when it is a number of
// milliseconds up to TrialMaxMs, else TrialMs.
func TrialMsOf(value string, set bool) int64 {
	if !set {
		return TrialMs
	}
	n, err := strconv.ParseFloat(strings.TrimSpace(value), 64)
	if err != nil || math.IsInf(n, 0) || math.IsNaN(n) {
		return TrialMs
	}
	ms := int64(math.Round(n))
	if ms <= 0 || ms > TrialMaxMs {
		return TrialMs
	}
	return ms
}

// TrialMsFromEnv is TrialMsOf GASHO_HUB_PROBATION_MS.
func TrialMsFromEnv() int64 {
	v, ok := os.LookupEnv("GASHO_HUB_PROBATION_MS")
	return TrialMsOf(v, ok)
}

// Record is the last update that went through (update.json), or the last one that went back by itself
// (rollback.json).
type Record struct {
	From  string
	To    string
	At    int64
	Error *string
}

// Trial is an update on trial (trial.json): the version it came from and went to, and how many times the new one was
// started.
type Trial struct {
	From   string
	To     string
	At     int64
	Starts int64
}

// object is a JSON object with its keys in the order given (as JSON.stringify writes an object literal); a nil value
// is left out.
type object []field

type field struct {
	key   string
	value any
}

func (o object) MarshalJSON() ([]byte, error) {
	var b bytes.Buffer
	b.WriteByte('{')
	first := true
	for _, f := range o {
		if f.value == nil {
			continue
		}
		if !first {
			b.WriteByte(',')
		}
		first = false
		k, _ := json.Marshal(f.key)
		v, err := marshal(f.value)
		if err != nil {
			return nil, err
		}
		b.Write(k)
		b.WriteByte(':')
		b.Write(v)
	}
	b.WriteByte('}')
	return b.Bytes(), nil
}

// marshal is JSON.stringify of a value: no HTML escaping.
func marshal(v any) ([]byte, error) {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	if err := e.Encode(v); err != nil {
		return nil, err
	}
	return bytes.TrimRight(b.Bytes(), "\n"), nil
}

func trialJSON(t Trial) object {
	return object{{"from", t.From}, {"to", t.To}, {"at", t.At}, {"starts", t.Starts}}
}

func readJSON(file string) (map[string]any, bool) {
	data, err := os.ReadFile(file)
	if err != nil {
		return nil, false
	}
	var v map[string]any
	if json.Unmarshal(data, &v) != nil || v == nil {
		return nil, false
	}
	return v, true
}

// number is a number of a record as JSON has it (typeof x === "number"): whole milliseconds.
func number(v any) (int64, bool) {
	n, ok := v.(float64)
	if !ok || math.IsInf(n, 0) || math.IsNaN(n) {
		return 0, false
	}
	return int64(n), true
}

// ReadRecord reads update.json or rollback.json; false when it is not there or not one.
func ReadRecord(file string) (Record, bool) {
	r, ok := readJSON(file)
	if !ok {
		return Record{}, false
	}
	from, ok1 := r["from"].(string)
	to, ok2 := r["to"].(string)
	at, ok3 := number(r["at"])
	if !ok1 || !ok2 || !ok3 {
		return Record{}, false
	}
	rec := Record{From: from, To: to, At: at}
	if e, ok := r["error"].(string); ok {
		rec.Error = &e
	}
	return rec, true
}

// ReadTrial reads trial.json; false when it is not there or not one.
func ReadTrial(file string) (Trial, bool) {
	t, ok := readJSON(file)
	if !ok {
		return Trial{}, false
	}
	from, ok1 := t["from"].(string)
	to, ok2 := t["to"].(string)
	if !ok1 || !ok2 || !install.IsVersion(from) || !install.IsVersion(to) {
		return Trial{}, false
	}
	at, _ := number(t["at"])
	starts, _ := number(t["starts"])
	return Trial{From: from, To: to, At: at, Starts: starts}, true
}

// jsonText is JSON.stringify(v, null, 2) and a newline.
func jsonText(value any) ([]byte, error) {
	compact, err := marshal(value)
	if err != nil {
		return nil, err
	}
	var text bytes.Buffer
	if err := json.Indent(&text, compact, "", "  "); err != nil {
		return nil, err
	}
	text.WriteByte('\n')
	return text.Bytes(), nil
}

// WriteJSON writes a file aside and renames it over the file, so that it is never read half written. What was written
// aside is not left when it fails.
func WriteJSON(file string, value any) error {
	text, err := jsonText(value)
	if err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d.tmp", file, os.Getpid())
	err = os.WriteFile(tmp, text, 0o644)
	if err == nil {
		err = os.Rename(tmp, file)
	}
	if err != nil {
		_ = os.Remove(tmp)
	}
	return err
}

// overwriteJSON writes value over the bytes of a file already there, the rest filled with spaces: it needs no new file,
// which a full disk or a folder that may not be written refuses (WriteJSON). A value longer than the file is refused.
func overwriteJSON(file string, value any) error {
	text, err := jsonText(value)
	if err != nil {
		return err
	}
	f, err := os.OpenFile(file, os.O_WRONLY, 0)
	if err != nil {
		return err
	}
	defer f.Close()
	st, err := f.Stat()
	if err != nil {
		return err
	}
	rest := int(st.Size()) - len(text)
	if rest < 0 {
		return fmt.Errorf("%s: %d bytes too short to write over", file, -rest)
	}
	_, err = f.WriteAt(append(text, bytes.Repeat([]byte(" "), rest)...), 0)
	return err
}

// Startable says whether versions/<version> holds a version that can be started: gasho-hub that may be run, or the
// TypeScript one's cli.js. A folder that another process is still putting in place (or removing) is not one.
func Startable(l install.Layout, version string) bool {
	dir := install.VersionDir(l, version)
	return install.Executable(install.BinaryIn(dir)) || install.IsFile(install.CLIIn(dir))
}

func notStartable(l install.Layout, version string) error {
	return fmt.Errorf("%s is not a whole version (no gasho-hub to run)", install.VersionDir(l, version))
}

// SwitchTo points `current` at version, at once: the link is made aside and renamed over the old one. Refused unless
// the version is there whole (Startable), so that `current` never links to a folder half put in place or removed.
func SwitchTo(l install.Layout, version string) error {
	if !Startable(l, version) {
		return notStartable(l, version)
	}
	if err := os.MkdirAll(l.Root, 0o755); err != nil {
		return err
	}
	tmp := fmt.Sprintf("%s.%d", l.Current, os.Getpid())
	_ = os.Remove(tmp)
	if err := os.Symlink(filepath.Join("versions", version), tmp); err != nil {
		return err
	}
	return os.Rename(tmp, l.Current)
}

// CurrentVersion is the version `current` links to; "" when it links to none.
func CurrentVersion(l install.Layout) string {
	target, err := os.Readlink(l.Current)
	if err != nil {
		return ""
	}
	version := filepath.Base(target)
	if !install.IsVersion(version) {
		return ""
	}
	return version
}

// CompareVersions orders x.y.z versions by their numbers.
func CompareVersions(a, b string) int {
	parts := func(s string) []uint64 {
		var out []uint64
		for _, p := range strings.Split(s, ".") {
			n, _ := strconv.ParseUint(p, 10, 64)
			out = append(out, n)
		}
		return out
	}
	pa, pb := parts(a), parts(b)
	for i := 0; i < len(pa) && i < len(pb); i++ {
		if pa[i] != pb[i] {
			if pa[i] < pb[i] {
				return -1
			}
			return 1
		}
	}
	return len(pa) - len(pb)
}

// InstalledVersions is the versions installed in `versions` (Go, Rust or TypeScript), oldest first.
func InstalledVersions(l install.Layout, node string) []string {
	entries, _ := os.ReadDir(l.Versions)
	names := []string{}
	for _, e := range entries {
		n := e.Name()
		if install.IsVersion(n) && install.ProgramIn(install.VersionDir(l, n), node) != nil {
			names = append(names, n)
		}
	}
	sort.SliceStable(names, func(i, j int) bool { return CompareVersions(names[i], names[j]) < 0 })
	return names
}

// BeginTrial starts the trial of to: written before `current` is switched, so that the new version's starts are
// counted.
func BeginTrial(l install.Layout, from, to string, now int64) error {
	if !Startable(l, to) {
		return notStartable(l, to)
	}
	if err := os.MkdirAll(l.Root, 0o755); err != nil {
		return err
	}
	_ = os.Remove(l.LastErrorFile)
	if err := WriteJSON(l.TrialFile, trialJSON(Trial{From: from, To: to, At: now})); err != nil {
		return err
	}
	return SwitchTo(l, to)
}

// PlanKind is what gasho-hub `start`, as the service, does first.
type PlanKind int

const (
	// PlanStart: no trial, or a trial of `current` that is not this version (started by hand): start.
	PlanStart PlanKind = iota
	// PlanDropTrial: a trial of another version than `current` (a switch that did not finish, one done by hand): forget
	// it, start.
	PlanDropTrial
	// PlanTry: the first start of this version on trial: count it, then start.
	PlanTry
	// PlanRollback: this version on trial started before and ended without being confirmed: go back to the version
	// before.
	PlanRollback
)

// PlanStart is what gasho-hub `start`, as the service, does first, by the trial on record (hasTrial) and the version
// `current` links to.
func PlanStartOf(trial Trial, hasTrial bool, current, version string) PlanKind {
	switch {
	case !hasTrial:
		return PlanStart
	case trial.To != current:
		return PlanDropTrial
	case trial.To != version:
		return PlanStart
	case trial.Starts >= 1:
		return PlanRollback
	}
	return PlanTry
}

// StartOnTrial is what gasho-hub `start`, as the service, does before anything else (the TypeScript launcher's
// launch): counts its start when it is on trial, or takes it back when it started before and was not confirmed:
// `current` goes back to the version before, with why (rollback.json). It returns the version it went back to (""
// when it did not); the process then ends with UpdateExitCode, for the service to start that one. Nothing here may
// fail the start: what cannot be read is no trial, and what cannot be written is logged.
func StartOnTrial(l install.Layout, version string, log func(string), now int64) string {
	trial, has := ReadTrial(l.TrialFile)
	switch PlanStartOf(trial, has, CurrentVersion(l), version) {
	case PlanStart:
		return ""
	case PlanDropTrial:
		_ = os.Remove(l.TrialFile)
		return ""
	case PlanTry:
		trial.Starts++
		if err := WriteJSON(l.TrialFile, trialJSON(trial)); err != nil {
			log(fmt.Sprintf("could not count the start on trial: %v", err))
		}
		return ""
	}
	from, to := trial.From, trial.To
	if install.ProgramIn(install.VersionDir(l, from), "node") == nil {
		log(fmt.Sprintf("%s did not start well, but %s is not installed any more; staying with %s", to, from, to))
		_ = os.Remove(l.TrialFile)
		return ""
	}
	why := EndedUnconfirmed
	if last, ok := readJSON(l.LastErrorFile); ok {
		if m, ok := last["message"].(string); ok && m != "" {
			why = m
		}
	}
	if err := SwitchTo(l, from); err != nil {
		log(fmt.Sprintf("%s did not start well, but could not go back to %s: %v", to, from, err))
		return ""
	}
	// The version before serves the screen itself, on gasho-web's port.
	if ServesScreen(install.VersionDir(l, from)) {
		if err := webrelease.Stop(context.Background()); err != nil {
			log(fmt.Sprintf("could not stop gasho-web for %s: %v", from, err))
		}
	}
	back := object{{"from", to}, {"to", from}, {"error", why}, {"at", now}}
	if err := WriteJSON(l.RollbackFile, back); err != nil {
		log(fmt.Sprintf("could not write %s: %v", l.RollbackFile, err))
	}
	_ = os.Remove(l.TrialFile)
	_ = os.Remove(l.LastErrorFile)
	log(fmt.Sprintf("%s did not start well; went back to %s: %s", to, from, why))
	return from
}

// StoppedOnTrial: a stop of version on trial (SIGTERM, a restart of the machine, the port still held by the version
// before) is not a failure: its next start tries it again. By the trial on record, so that it holds from the moment
// StartOnTrial counted the start.
func StoppedOnTrial(l install.Layout, version string) {
	trial, ok := ReadTrial(l.TrialFile)
	if !ok || trial.To != version || trial.Starts == 0 {
		return
	}
	trial.Starts = 0
	if WriteJSON(l.TrialFile, trialJSON(trial)) == nil {
		return
	}
	// When it cannot be written over either, the next start goes back: better than not starting at all.
	_ = overwriteJSON(l.TrialFile, trialJSON(trial))
}

// RecordFailure writes, on trial, why version is ending: its next start goes back to the version before, with it.
func RecordFailure(l install.Layout, version, message string, now int64) {
	trial, ok := ReadTrial(l.TrialFile)
	if !ok || trial.To != version || trial.Starts == 0 {
		return
	}
	units := utf16.Encode([]rune(message))
	if len(units) > 2000 {
		message = string(utf16.Decode(units[:2000]))
	}
	_ = WriteJSON(l.LastErrorFile, object{{"message", message}, {"at", now}})
}

// base36 is Date.now().toString(36).
func base36(n int64) string { return strconv.FormatInt(max(n, 0), 36) }

// StagingDir is a hidden folder of `versions` to put version together in, before it is renamed into place (Prune
// removes one an install left).
func StagingDir(l install.Layout, version string) string {
	return filepath.Join(l.Versions, fmt.Sprintf(".%s-%d-%s", version, os.Getpid(), base36(NowMs())))
}

// WholeRelease says whether dir holds a whole release: gasho-hub that may be run. Since 1.2.0 a release has no screen:
// gasho-web serves it (4rtofl/Gasho.Epic#4).
func WholeRelease(dir string) bool {
	return install.Executable(install.BinaryIn(dir))
}

// gashoWebSince is the first version that serves no screen (its manifest is the first to say gashoWeb).
const gashoWebSince = "1.2.0"

// ServesScreen says whether the version in dir serves the screen itself, on 7740 (the versions before 1.2.0, the
// TypeScript ones too): going back to it, gasho-web is stopped to free its port.
func ServesScreen(dir string) bool {
	return install.IsFile(filepath.Join(dir, install.Web, "index.html")) || install.IsFile(install.CLIIn(dir))
}

// FinishVersion renames a release put together in staged (a hidden folder of `versions`) into versions/<version>,
// replacing a folder there that is not a whole install.
func FinishVersion(l install.Layout, version, staged string) (string, error) {
	return finishVersion(l, version, staged, false)
}

// finishVersion is FinishVersion of a release that must have its screen (screen: a version before 1.2.0), or not.
func finishVersion(l install.Layout, version, staged string, screen bool) (string, error) {
	dir := install.VersionDir(l, version)
	if !WholeRelease(staged) {
		return "", fmt.Errorf("Gasho サーバー %s の tarball に gasho-hub がありません。", version)
	}
	if screen && !ServesScreen(staged) {
		return "", fmt.Errorf("Gasho サーバー %s の tarball に、gasho-hub と web/index.html がそろっていません。", version)
	}
	_ = os.RemoveAll(dir)
	if err := os.Rename(staged, dir); err != nil {
		return "", fmt.Errorf("%s: %v", dir, errText(err))
	}
	return dir, nil
}

func errText(err error) string {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err.Error()
	}
	if le, ok := errors.AsType[*os.LinkError](err); ok {
		return le.Err.Error()
	}
	return err.Error()
}

// InstallVersion installs version in its folder of `versions` from the releases at releases, unless it is there (then
// it is used as it is, the TypeScript one too). It returns its folder and whether it was installed now. The tarball is
// downloaded and unpacked beside the versions in hidden places (removed whatever happens), checked, and renamed into
// place, so that a folder of `versions` is always a whole install.
func InstallVersion(ctx context.Context, l install.Layout, version, node, releases string) (string, bool, error) {
	return InstallVersionOf(ctx, l, version, node, releases, nil)
}

// InstallVersionOf is InstallVersion with the release's manifest, when it was fetched already (nil: fetched here).
func InstallVersionOf(ctx context.Context, l install.Layout, version, node, releases string, manifest *release.Manifest) (string, bool, error) {
	dir := install.VersionDir(l, version)
	if install.ProgramIn(dir, node) != nil {
		return dir, false, nil
	}
	if major, _, _ := strings.Cut(version, "."); major != "1" {
		if strings.HasPrefix(version, "0.") {
			return "", false, fmt.Errorf("Gasho サーバー %s は TS 版（npm の 0.x）で、このマシンに入っていないので、Gasho からは入れられません。TS 版へは、入っている版（前の版）にだけ戻せます。", version)
		}
		return "", false, fmt.Errorf("Gasho サーバー %s は 1.x ではないので、この版からは更新できません。", version)
	}
	if manifest == nil {
		m, err := release.FetchManifest(ctx, releases, version)
		if err != nil {
			return "", false, err
		}
		manifest = &m
	}
	machine := install.Machine()
	asset, ok := manifest.Platforms[machine]
	if !ok {
		return "", false, fmt.Errorf("Gasho サーバー %s には、このマシン（%s）のものがありません。", version, machine)
	}
	if err := os.MkdirAll(l.Versions, 0o755); err != nil {
		return "", false, fmt.Errorf("%s: %v", l.Versions, errText(err))
	}
	staged := StagingDir(l, version)
	tarball := staged + ".tar.gz"
	defer os.Remove(tarball)
	defer os.RemoveAll(staged)
	if err := release.Download(ctx, release.AssetURL(releases, version, asset), asset, tarball); err != nil {
		return "", false, err
	}
	if err := os.Mkdir(staged, 0o755); err != nil {
		return "", false, fmt.Errorf("%s: %v", staged, errText(err))
	}
	if err := release.Unpack(tarball, staged); err != nil {
		return "", false, err
	}
	dir, err := finishVersion(l, version, staged, !manifest.GashoWeb)
	if err != nil {
		return "", false, err
	}
	return dir, true, nil
}

// run runs a command for an update: its stdout, or the end of what it said.
func run(ctx context.Context, argv []string, cwd string, timeout time.Duration) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	c := exec.CommandContext(ctx, argv[0], argv[1:]...)
	c.Dir = cwd
	var stdout, stderr bytes.Buffer
	c.Stdout, c.Stderr = &stdout, &stderr
	err := c.Run()
	if ctx.Err() == context.DeadlineExceeded {
		return "", errors.New("時間がかかりすぎたので止めました")
	}
	out := strings.ToValidUTF8(stdout.String(), "�")
	if err == nil {
		return out, nil
	}
	exit, ok := errors.AsType[*exec.ExitError](err)
	if !ok {
		return "", err
	}
	text := strings.ToValidUTF8(stderr.String(), "�") + "\n" + out
	lines := strings.Split(strings.TrimSpace(text), "\n")
	said := strings.Join(lines[max(0, len(lines)-5):], "\n")
	if said == "" {
		return "", fmt.Errorf("Command failed: %s (%s)", strings.Join(argv, " "), exit.ProcessState)
	}
	return "", errors.New(said)
}

// CopyDB copies the database to a file (a consistent copy while the Gasho server keeps it open).
type CopyDB func(ctx context.Context, to string) error

// NoDB is the copy of a database that is not there: nothing.
func NoDB(context.Context, string) error { return nil }

// CheckVersion checks an installed version before anything changes: it runs and says it is version (and a TypeScript
// version's launcher loads); and it opens (migrating) a copy of the database, when there is one. The error says why it
// does not pass, in words for the screen.
func CheckVersion(ctx context.Context, dir, version, node, dbFile, scratch string, copyDB CopyDB) error {
	return CheckVersionOf(ctx, dir, version, node, dbFile, scratch, copyDB, false)
}

// CheckVersionOf is CheckVersion of a version that must serve its screen (screen: one before 1.2.0, which an update
// goes back to), or of one that leaves it to gasho-web, whose screen is not looked for.
func CheckVersionOf(ctx context.Context, dir, version, node, dbFile, scratch string, copyDB CopyDB, screen bool) error {
	argv := install.ProgramIn(dir, node)
	if argv == nil {
		argv = []string{install.BinaryIn(dir)}
	}
	with := func(args ...string) []string { return append(append([]string{}, argv...), args...) }
	out, err := run(ctx, with("version"), dir, checkTimeout)
	if err != nil {
		return fmt.Errorf("入れた Gasho サーバー %s が起動しませんでした：%v", version, err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	said := strings.TrimSpace(lines[len(lines)-1])
	if said != version {
		if said == "" {
			said = "不明な版"
		}
		return fmt.Errorf("入れた Gasho サーバーが %s ではなく %s でした。", version, said)
	}
	ts := !install.Executable(install.BinaryIn(dir))
	web := install.WebIn(dir)
	needed := []string{}
	if screen {
		needed = append(needed, filepath.Join(web, "index.html"), filepath.Join(web, "build.json"))
	}
	if ts {
		needed = append(needed, install.TSLauncherIn(dir))
	}
	for _, file := range needed {
		if _, err := os.Stat(file); err != nil {
			shown := file
			if rel, err := filepath.Rel(dir, file); err == nil && !strings.HasPrefix(rel, "..") {
				shown = rel
			}
			return fmt.Errorf("入れた Gasho サーバー %s に %s がありません。", version, shown)
		}
	}
	if ts {
		launcher := []string{node, install.TSLauncherIn(dir), "--check"}
		if _, err := run(ctx, launcher, dir, checkTimeout); err != nil {
			return fmt.Errorf("入れた Gasho サーバー %s の launcher が動きませんでした：%v", version, err)
		}
	}
	if _, err := os.Stat(dbFile); err != nil {
		return nil
	}
	if err := os.MkdirAll(scratch, 0o755); err != nil {
		return fmt.Errorf("%s: %v", scratch, errText(err))
	}
	copy := filepath.Join(scratch, fmt.Sprintf(".check-db-%d-%s.db", os.Getpid(), base36(NowMs())))
	defer RemoveDB(copy)
	if err := copyDB(ctx, copy); err != nil {
		return err
	}
	if _, err := run(ctx, with("check-db", copy), dir, checkTimeout); err != nil {
		return fmt.Errorf("入れた Gasho サーバー %s では、データベース（の写し）を開けませんでした：%v", version, err)
	}
	return nil
}

// RemoveDB removes a database file with its write-ahead log.
func RemoveDB(file string) {
	for _, suffix := range []string{"", "-wal", "-shm"} {
		_ = os.Remove(file + suffix)
	}
}

// DBCopyBefore is the copy of the database kept before an update to version (to go back by hand if ever needed).
func DBCopyBefore(dbFile, version string) string { return dbFile + ".before-" + version }

// EnsureLauncher puts the TypeScript launcher beside `current`, for a TypeScript version, from that version when it is
// not there (the service's script runs it; the TypeScript gasho-hub puts its own there once confirmed).
func EnsureLauncher(l install.Layout, dir string) error {
	if !install.IsFile(install.CLIIn(dir)) || install.IsFile(l.Launcher) {
		return nil
	}
	tmp := fmt.Sprintf("%s.%d.tmp", l.Launcher, os.Getpid())
	data, err := os.ReadFile(install.TSLauncherIn(dir))
	if err == nil {
		err = os.WriteFile(tmp, data, 0o644)
	}
	if err == nil {
		err = os.Rename(tmp, l.Launcher)
	}
	if err != nil {
		return fmt.Errorf("%s: %v", l.Launcher, errText(err))
	}
	return nil
}
