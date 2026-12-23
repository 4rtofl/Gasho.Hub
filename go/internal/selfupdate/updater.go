// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package selfupdate

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/release"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/webrelease"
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
	// WebReleases is where gasho-web's releases are (webrelease.ReleasesBase), for an update to a version that moves
	// to gasho-web (web.go).
	WebReleases string
	// PortSetting is what decides where the Gasho server and gasho-web listen (PortSettingFromEnv by default).
	PortSetting func() PortSetting
	// NotFollowing is the connected gasho-daemons that would not follow the Gasho server to its new port (nil: none
	// is asked about).
	NotFollowing func(ctx context.Context) ([]relay.NotFollowing, error)
	// PrepareWeb gets gasho-web ready in web-release/ (webrelease.Prepare by default).
	PrepareWeb func(ctx context.Context, l install.Layout, base string) (webrelease.Prepared, error)
	// HubPort is this Gasho server's port, which gasho-web must say it is on.
	HubPort int
	// Web starts and stops gasho-web (on this machine by default).
	Web WebControl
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
	if o.Now == nil {
		o.Now = NowMs
	}
	if o.CopyDB == nil {
		o.CopyDB = NoDB
	}
	if o.PortSetting == nil {
		o.PortSetting = PortSettingFromEnv
	}
	if o.PrepareWeb == nil {
		o.PrepareWeb = webrelease.Prepare
	}
	if o.WebReleases == "" {
		o.WebReleases = webrelease.ReleasesBase()
	}
	if o.Web == nil {
		o.Web = webControl{l: o.Setup.Layout, hubPort: o.HubPort, setting: o.PortSetting, log: o.Log}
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
	installed := InstalledVersions(l, u.o.Node)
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
	go u.run(version)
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
	web := false
	err := u.tryUpdate(context.Background(), version, &held, &unchecked, &web)
	if err == nil {
		return
	}
	u.o.Log(fmt.Sprintf("update to %s failed: %v", version, err))
	if held {
		u.hold("")
	}
	// gasho-web got ready for a version that is not switched to is not kept.
	if web {
		_ = webrelease.Remove(u.Layout())
	}
	// A version installed now that did not pass its checks is not kept, nor offered as installed.
	if unchecked != "" {
		_ = os.RemoveAll(unchecked)
		installed := InstalledVersions(u.Layout(), u.o.Node)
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

func (u *Updater) tryUpdate(ctx context.Context, version string, held *bool, unchecked *string, web *bool) error {
	l, node := u.Layout(), u.o.Node
	manifest, err := u.manifestOf(ctx, version)
	if err != nil {
		return err
	}
	gashoWeb := manifest != nil && manifest.GashoWeb
	setting := PortSetting{}
	if gashoWeb {
		if setting, err = u.readyToMove(ctx); err != nil {
			return err
		}
	}
	dir, isNew, err := InstallVersionOf(ctx, l, version, node, u.o.Releases, manifest)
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
	screen := !gashoWeb
	if manifest == nil {
		// Gone back to: by its version too, so that one that has lost its screen is refused, not taken for one without.
		screen = CompareVersions(version, gashoWebSince) < 0 || ServesScreen(dir)
	}
	if err := CheckVersionOf(ctx, dir, version, node, u.o.DBFile, l.Root, u.o.CopyDB, screen); err != nil {
		return err
	}
	if gashoWeb {
		*web = true
		if _, err := u.o.PrepareWeb(ctx, l, u.o.WebReleases); err != nil {
			return fmt.Errorf("画面を受け持つ gasho-web を用意できなかったので、更新をやめました（Gasho サーバーは %s のまま、画面もこれまでどおり動いています）：%v", u.o.Version, err)
		}
	}
	*unchecked = ""
	if err := EnsureLauncher(l, dir); err != nil {
		return err
	}
	u.Load()
	u.step(version, "drain")
	u.hold(Holding)
	*held = true
	if err := u.drain(); err != nil {
		return err
	}
	// A gasho-daemon may have connected meanwhile.
	if gashoWeb && setting.Moves() {
		if _, err := u.readyToMove(ctx); err != nil {
			return err
		}
	}
	// Back to a version that serves the screen itself, on gasho-web's port: gasho-web gives it up first.
	back := ServesScreen(dir)
	if back {
		if err := u.o.Web.Stop(ctx); err != nil {
			u.restartWeb(ctx)
			return fmt.Errorf("gasho-web を止められなかったので、%s に戻るのをやめました：%v", version, err)
		}
	}
	// The database as it was before the new version touched it, to go back by hand if ever needed.
	if _, err := os.Stat(u.o.DBFile); err == nil {
		copy := DBCopyBefore(u.o.DBFile, version)
		RemoveDB(copy)
		if err := u.o.CopyDB(ctx, copy); err != nil {
			if back {
				u.restartWeb(ctx)
			}
			return err
		}
	}
	// A version still on trial is replaced as if it had been confirmed: it is the one the new version came from.
	if err := BeginTrial(l, u.o.Version, version, u.o.Now()); err != nil {
		if back {
			u.restartWeb(ctx)
		}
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

// restartWeb starts gasho-web again after an update that stopped it did not go through.
func (u *Updater) restartWeb(ctx context.Context) {
	if err := u.o.Web.Ensure(ctx); err != nil {
		u.o.Log(fmt.Sprintf("could not start gasho-web again: %v", err))
	}
}

// manifestOf is the manifest of a newer 1.x version to update to, which says whether it moves to gasho-web; nil for
// a version this one goes back to, or one InstallVersion refuses (it says why). One installed already is not looked
// up: it moves to gasho-web when it has no screen beside it (every release before those had one).
func (u *Updater) manifestOf(ctx context.Context, version string) (*release.Manifest, error) {
	if major, _, _ := strings.Cut(version, "."); major != "1" || CompareVersions(version, u.o.Version) <= 0 {
		return nil, nil
	}
	if dir := install.VersionDir(u.Layout(), version); install.Executable(install.BinaryIn(dir)) {
		return &release.Manifest{Version: version, GashoWeb: !ServesScreen(dir)}, nil
	}
	m, err := release.FetchManifest(ctx, u.o.Releases, version)
	if err != nil {
		return nil, err
	}
	return &m, nil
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
		u.o.Log(fmt.Sprintf("could not write %s, so %s stays on trial until a later start: %v", l.UpdateFile, u.o.Version, err))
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
			err = os.RemoveAll(path)
		} else {
			err = os.Remove(path)
		}
		if err != nil {
			u.o.Log(fmt.Sprintf("could not remove %s: %v", path, err))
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
