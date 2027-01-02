// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package selfupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"sync"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

// Setup is how this gasho-hub was installed and runs, for updates from Gasho.
type Setup struct {
	Install install.Install
	Layout  install.Layout
	// Service: run as the service (service.RunAsService).
	Service bool
	// ServiceFile is the service's file ("" when there is none): an update to a Go version checks that it runs the
	// script that starts one.
	ServiceFile string
}

// Options are what the Updater works with.
type Options struct {
	Setup Setup
	// Version is the running version.
	Version string
	Node    string
	// Releases is where the versions are downloaded from (install.ReleasesBase).
	Releases string
	DBFile   string
	CopyDB   CopyDB
	// InFlight is the commands under way that an update waits for.
	InFlight func() int
	// Hold refuses new commands with why, or takes them again ("").
	Hold func(why string)
	// Changed: Info changed (sent to the browsers).
	Changed func()
	// Exit ends the process, for the service to start the new version.
	Exit  func(code int)
	Drain time.Duration
	Poll  time.Duration
	Now   func() int64
	// Log writes a line of the log (hublog.Log by default).
	Log func(string)
	// Warn is Log for what went wrong (hublog.Warn by default).
	Warn func(string)
}

type state struct {
	progress   map[string]any
	failed     map[string]any
	installed  []string
	previous   string
	rolledBack map[string]any
	// trial is this version's trial, when it was started by an update as the service and is not confirmed yet.
	trial    Trial
	hasTrial bool
}

// Updater is the update of this Gasho server from Gasho: whether it can be, the one under way, and this version's
// trial.
type Updater struct {
	o  Options
	mu sync.Mutex
	s  state
}

// New makes the Updater.
func New(o Options) *Updater {
	if o.Log == nil {
		o.Log = hublog.Log
	}
	if o.Warn == nil {
		o.Warn = hublog.Warn
	}
	if o.Now == nil {
		o.Now = NowMs
	}
	if o.CopyDB == nil {
		o.CopyDB = NoDB
	}
	return &Updater{o: o}
}

// Layout is where the versions are.
func (u *Updater) Layout() install.Layout { return u.o.Setup.Layout }

func (u *Updater) managed() bool { return u.o.Setup.Install.Managed }

func progress(version, step string, at int64) map[string]any {
	return map[string]any{"version": version, "step": step, "at": at}
}

func stepLog(step string) string {
	switch step {
	case "install":
		return "installing"
	case "check":
		return "checking"
	case "drain":
		return "waiting for the commands under way"
	case "restart":
		return "switched; ending so that the service starts it"
	}
	return "on trial"
}

// RepoReason is why a gasho-hub built from a clone (or run from anywhere but the layout) cannot be updated from Gasho.
const RepoReason = relay.RepoUpdateReason

// RepoInfo is what a gasho-hub built from a clone tells browsers of its update.
func RepoInfo() map[string]any { return map[string]any{"canUpdate": false, "reason": RepoReason} }

func failure(error string) map[string]any { return map[string]any{"ok": false, "error": error} }

// Load reads the versions installed beside this one, the one it replaced, its trial and what went back by itself.
func (u *Updater) Load() {
	if !u.managed() {
		return
	}
	l, version := u.Layout(), u.o.Version
	installed := u.installedVersions()
	trial, hasTrial := ReadTrial(l.TrialFile)
	record, hasRecord := ReadRecord(l.UpdateFile)
	back, hasBack := ReadRecord(l.RollbackFile)
	now := u.o.Now()
	u.mu.Lock()
	defer u.mu.Unlock()
	// Only the service's process counts its starts (StartOnTrial); one started by hand is not on trial.
	u.s.hasTrial = hasTrial && u.o.Setup.Service && trial.To == version
	u.s.trial = trial
	// On trial, the version to go back to is the one the trial came from; after it, the one the record names.
	from := ""
	if u.s.hasTrial {
		from = trial.From
	} else if hasRecord && record.To == version {
		from = record.From
	}
	u.s.previous = ""
	if contains(installed, from) {
		u.s.previous = from
	}
	u.s.installed = installed
	u.s.rolledBack = nil
	if hasBack && back.To == version && now-back.At < rollbackShownMs {
		rb := map[string]any{"from": back.From, "to": back.To, "at": back.At}
		if back.Error != nil {
			rb["error"] = *back.Error
		}
		u.s.rolledBack = rb
	}
	if u.s.hasTrial && u.s.progress == nil {
		u.s.progress = progress(version, "trial", trial.At)
	}
}

// installedVersions is the versions installed that this one can switch to: none that serves the screen itself.
func (u *Updater) installedVersions() []string {
	return slices.DeleteFunc(InstalledVersions(u.Layout(), u.o.Node), ServesScreen)
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// OnTrial says whether this version is on trial (just started by an update).
func (u *Updater) OnTrial() bool {
	u.mu.Lock()
	defer u.mu.Unlock()
	return u.s.hasTrial
}

// CannotTakeOver is why this version, on trial after one that serves the screen itself (updated to from its screen), goes
// back to it: this one has no screen to take over with (4rtofl/Gasho.Epic#1020). Checked before the port is taken, so
// that the version before is back at once, as it was. nil in any other start.
func (u *Updater) CannotTakeOver() error {
	u.mu.Lock()
	trial, has := u.s.trial, u.s.hasTrial
	u.mu.Unlock()
	if !has || !ServesScreen(trial.From) {
		return nil
	}
	return fmt.Errorf("Gasho サーバー %s は画面を配らないので、画面を自分で配る %s からは、画面での更新では上げられません（%s に戻りました）。Gasho サーバーのマシンで %s を実行して入れ直してください。画面は Gasho Canary のアプリで開きます。", u.o.Version, trial.From, trial.From, install.InstallCommand())
}

// Info is HubUpdateInfo of @gasho/protocol.
func (u *Updater) Info() map[string]any {
	if !u.managed() {
		return RepoInfo()
	}
	if !u.o.Setup.Service {
		return map[string]any{
			"canUpdate": false,
			"reason":    "常駐させずに動かしているので、Gasho からは更新できません。Gasho サーバーのマシンでこのコマンドを実行すると、常駐させて Gasho から更新できるようになります。",
			"command":   install.InstallCommand(),
		}
	}
	u.mu.Lock()
	defer u.mu.Unlock()
	info := map[string]any{"canUpdate": true}
	installed := []any{}
	for _, v := range u.s.installed {
		if v != u.o.Version {
			installed = append(installed, v)
		}
	}
	if len(installed) > 0 {
		info["installed"] = installed
	}
	if u.s.previous != "" {
		info["previous"] = u.s.previous
	}
	if u.s.progress != nil {
		info["progress"] = u.s.progress
	}
	if u.s.failed != nil {
		info["failed"] = u.s.failed
	}
	if u.s.rolledBack != nil {
		info["rolledBack"] = u.s.rolledBack
	}
	return info
}

// Start begins an update to version (or back to it); the result (a CommandResult) says whether it has begun.
func (u *Updater) Start(version string) map[string]any {
	info := u.Info()
	if info["canUpdate"] != true {
		reason, ok := info["reason"].(string)
		if !ok {
			reason = "Gasho からは更新できません。"
		}
		return failure(reason)
	}
	if !install.IsVersion(version) {
		return failure("版の指定が正しくありません。")
	}
	if ServesScreen(version) {
		return failure(NotGoneBackTo(version).Error())
	}
	if version == u.o.Version {
		return failure(fmt.Sprintf("すでに %s で動いています。", version))
	}
	u.mu.Lock()
	if p := u.s.progress; p != nil && p["step"] != "trial" {
		u.mu.Unlock()
		return failure(fmt.Sprintf("%v に更新している途中です。", p["version"]))
	}
	u.s.failed = nil
	u.mu.Unlock()
	// At once, as the TypeScript one does before its first await: a second start is refused meanwhile.
	u.step(version, "install")
	hublog.Go(func() { u.run(version) })
	return map[string]any{"ok": true}
}

func (u *Updater) step(version, step string) {
	u.mu.Lock()
	u.s.progress = progress(version, step, u.o.Now())
	u.mu.Unlock()
	u.o.Log(fmt.Sprintf("update to %s: %s", version, stepLog(step)))
	u.changed()
}

func (u *Updater) changed() {
	if u.o.Changed != nil {
		u.o.Changed()
	}
}

func (u *Updater) hold(why string) {
	if u.o.Hold != nil {
		u.o.Hold(why)
	}
}

func (u *Updater) run(version string) {
	held := false
	unchecked := ""
	err := u.tryUpdate(context.Background(), version, &held, &unchecked)
	if err == nil {
		return
	}
	u.o.Warn(fmt.Sprintf("update to %s failed: %v", version, err))
	if held {
		u.hold("")
	}
	// A version installed now that did not pass its checks is not kept, nor offered as installed.
	if unchecked != "" {
		_ = sys.RemoveTree(unchecked)
		installed := u.installedVersions()
		u.mu.Lock()
		u.s.installed = installed
		u.mu.Unlock()
	}
	now := u.o.Now()
	u.mu.Lock()
	u.s.progress = nil
	if u.s.hasTrial {
		u.s.progress = progress(u.o.Version, "trial", u.s.trial.At)
	}
	u.s.failed = map[string]any{"version": version, "error": err.Error(), "at": now}
	u.mu.Unlock()
	u.changed()
}

func (u *Updater) tryUpdate(ctx context.Context, version string, held *bool, unchecked *string) error {
	l, node := u.Layout(), u.o.Node
	dir, isNew, err := InstallVersion(ctx, l, version, node, u.o.Releases)
	if err != nil {
		return err
	}
	if isNew {
		*unchecked = dir
	}
	// A service's file of the TypeScript form runs its launcher alone: a Go version would neither start nor go back.
	if install.Executable(install.BinaryIn(dir)) {
		if err := u.checkServiceStartsBinary(version); err != nil {
			return err
		}
	}
	u.step(version, "check")
	if err := CheckVersion(ctx, dir, version, node, u.o.DBFile, l.Root, u.o.CopyDB); err != nil {
		return err
	}
	*unchecked = ""
	u.Load()
	u.step(version, "drain")
	u.hold(Holding)
	*held = true
	if err := u.drain(); err != nil {
		return err
	}
	// The database as it was before the new version touched it, to go back by hand if ever needed.
	if _, err := os.Stat(u.o.DBFile); err == nil {
		copy := DBCopyBefore(u.o.DBFile, version)
		RemoveDB(copy)
		if err := u.o.CopyDB(ctx, copy); err != nil {
			return err
		}
	}
	// A version still on trial is replaced as if it had been confirmed: it is the one the new version came from.
	if err := BeginTrial(l, u.o.Version, version, u.o.Now()); err != nil {
		return err
	}
	u.mu.Lock()
	u.s.hasTrial = false
	u.mu.Unlock()
	u.step(version, "restart")
	time.Sleep(exitDelay)
	u.o.Exit(UpdateExitCode)
	return nil
}

func (u *Updater) checkServiceStartsBinary(version string) error {
	file := u.o.Setup.ServiceFile
	if file != "" {
		if text, err := os.ReadFile(file); err == nil && service.RunsScript(string(text), u.Layout()) {
			return nil
		}
	}
	shown := file
	if shown == "" {
		shown = "不明"
	}
	return fmt.Errorf("Gasho サーバー %s は TS 版の launcher では起動できないので、このマシンの常駐の設定（%s）では動きません。Gasho サーバーのマシンで %s を実行してから、もう一度更新してください。", version, shown, install.InstallCommand())
}

// drain waits until no command is under way; it gives up after a while (nothing has changed yet).
func (u *Updater) drain() error {
	inFlight := u.o.InFlight
	if inFlight == nil {
		inFlight = func() int { return 0 }
	}
	until := time.Now().Add(u.o.Drain)
	for n := inFlight(); n > 0; n = inFlight() {
		if !time.Now().Before(until) {
			return fmt.Errorf("処理中の命令（セッションへの送信、起動、プラグインの追加など）が %d 件、終わらなかったので、更新をやめました。終わってから、もう一度更新してください。", n)
		}
		time.Sleep(u.o.Poll)
	}
	return nil
}

// Confirm ends this version's trial once it has been up for a while and its checks passed: the record for going
// back, and the versions and copies of the database no longer needed. When the record cannot be written, the trial, which
// names the version before, stays with that version, and the next start confirms this one.
func (u *Updater) Confirm() {
	u.mu.Lock()
	trial, has := u.s.trial, u.s.hasTrial
	u.mu.Unlock()
	if !has {
		return
	}
	l := u.Layout()
	// The version that went back last: its copy of the database (taken before it migrated it) stays.
	rolledBack := ""
	if r, ok := ReadRecord(l.RollbackFile); ok {
		rolledBack = r.From
	}
	record := object{{"from", trial.From}, {"to", u.o.Version}, {"at", u.o.Now()}}
	if err := WriteJSON(l.UpdateFile, record); err != nil {
		u.o.Warn(fmt.Sprintf("could not write %s, so %s stays on trial until a later start: %v", l.UpdateFile, u.o.Version, err))
		// Not a failure of this version: its next start does not go back, however this one ends.
		StoppedOnTrial(l, u.o.Version)
		return
	}
	// Not the trial of a version an update under way has just switched to.
	if t, ok := ReadTrial(l.TrialFile); ok && t.To == u.o.Version {
		_ = os.Remove(l.TrialFile)
	}
	_ = os.Remove(l.RollbackFile)
	_ = os.Remove(l.LastErrorFile)
	u.mu.Lock()
	u.s.hasTrial = false
	if u.s.progress != nil && u.s.progress["step"] == "trial" {
		u.s.progress = nil
	}
	u.mu.Unlock()
	u.o.Log(fmt.Sprintf("%s started well; it is no longer on trial", u.o.Version))
	u.Load()
	u.Prune()
	u.pruneDBCopies(rolledBack)
	u.changed()
}

// RecordFailure writes, on trial, why this version is ending: its next start goes back to the version before, with
// it.
func (u *Updater) RecordFailure(message string) {
	if u.OnTrial() {
		RecordFailure(u.Layout(), u.o.Version, message, u.o.Now())
	}
}

// StoppedOnTrial: on trial, a stop is not a failure: the next start tries this version again.
func (u *Updater) StoppedOnTrial() {
	if u.OnTrial() {
		StoppedOnTrial(u.Layout(), u.o.Version)
	}
}

// Prune removes the folders of the versions no longer needed (all but the running one, the one to go back to and the
// one `current` links to) and what an update left half done, and returns the versions removed. The copies of the
// database are not touched here: a start after going back must keep the copy from before the version that migrated it
// (pruneDBCopies, at a confirm only).
func (u *Updater) Prune() []string {
	u.mu.Lock()
	previous := u.s.previous
	busy := u.s.progress != nil && u.s.progress["step"] != "trial"
	trial, hasTrial := u.s.trial, u.s.hasTrial
	u.mu.Unlock()
	if !u.managed() || busy {
		return nil
	}
	l := u.Layout()
	if !hasTrial {
		// What the versions 1.1.0 to 1.128.0 got ready of gasho-web as they updated to this one, and their note of having
		// started it. gasho-web itself, installed elsewhere, is left as it is.
		for _, name := range []string{"web-release", "web-started.json"} {
			_ = os.RemoveAll(filepath.Join(l.Root, name))
		}
	}
	keep := []string{u.o.Version}
	if previous != "" {
		keep = append(keep, previous)
	}
	if hasTrial {
		keep = append(keep, trial.From)
	}
	if r, ok := ReadRecord(l.UpdateFile); ok && r.To == u.o.Version {
		keep = append(keep, r.From)
	}
	if c := CurrentVersion(l); c != "" {
		keep = append(keep, c)
	}
	entries, _ := os.ReadDir(l.Versions)
	var removed []string
	for _, e := range entries {
		name := e.Name()
		leftover := strings.HasPrefix(name, ".")
		if !leftover && (!install.IsVersion(name) || contains(keep, name)) {
			continue
		}
		path := filepath.Join(l.Versions, name)
		var err error
		if st, lerr := os.Lstat(path); lerr == nil && st.IsDir() {
			err = sys.RemoveTree(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			u.o.Warn(fmt.Sprintf("could not remove %s: %v", path, err))
			continue
		}
		if !leftover {
			removed = append(removed, name)
		}
	}
	if len(removed) > 0 {
		u.o.Log("removed the versions no longer used: " + strings.Join(removed, ", "))
		u.Load()
	}
	return removed
}

// pruneDBCopies removes, at a confirm, the copies of the database (hub.db.before-<version>) but this version's and
// keep's (the version that went back last).
func (u *Updater) pruneDBCopies(keep string) {
	if !u.managed() {
		return
	}
	dir, name := filepath.Split(u.o.DBFile)
	if dir == "" || name == "" {
		return
	}
	prefix := name + ".before-"
	kept := []string{prefix + u.o.Version}
	if keep != "" {
		kept = append(kept, prefix+keep)
	}
	entries, _ := os.ReadDir(dir)
	for _, e := range entries {
		n := e.Name()
		if strings.HasPrefix(n, prefix) && !contains(kept, n) {
			_ = os.Remove(filepath.Join(dir, n))
		}
	}
}
