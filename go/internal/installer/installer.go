// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package installer is `gasho-hub install`: what install.sh runs once it has downloaded a release, checked it and
// unpacked it (src/installer.rs of the Rust gasho-hub, as gasho-daemon's). It puts the release in its folder of the
// layout (versions/<version>/, flat, as the tarball has it), links ~/.local/bin/gasho-hub to `current`'s, writes the
// service's file (systemd, launchd) and, by what it finds installed:
//
//   - another version, of 1.2.0 or after: takes over from it as an update does. It checks the
//     release on a copy of the database, keeps the database as it was (hub.db.before-<version>), writes trial.json
//     (from that version, to this one), switches `current`, has the service manager start this version, and waits
//     until its trial ends: confirmed (0), gone back to the version before by itself (1), or still not settled (2)
//   - this version: sets the service's file and the links right, and starts the service when it does not run, unless
//     the port is in use; one that runs is left alone, or restarted when its file changed. A switch to this version
//     that was cut off before this version started is done again, as above
//   - nothing: switches `current` to it and starts the service; both are as they were when it cannot be started
//   - a version from before 1.2.0 (the TypeScript gasho-hub 0.x too), which serves the screen itself: this one is put in
//     its place as when there is nothing, with no trial and no way back by itself (4rtofl/Gasho.Epic#1020); the
//     database is kept as it was
//
// Also here: `service install`, `service use` and `service print`.
package installer

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

const (
	// ExitRolledBack is how `gasho-hub install` ends when the version it took over from came back.
	ExitRolledBack = 1
	// ExitUnsettled is how it ends when the trial had not ended.
	ExitUnsettled = 2
)

// ---- putting a release in place ----

// copyTree copies a file, a folder (with what is in it) or a link, keeping the mode of files.
func copyTree(from, to string) error {
	st, err := os.Lstat(from)
	if err != nil {
		return err
	}
	switch {
	case st.Mode()&os.ModeSymlink != 0:
		target, err := os.Readlink(from)
		if err != nil {
			return err
		}
		return os.Symlink(target, to)
	case st.IsDir():
		if err := os.Mkdir(to, 0o755); err != nil {
			return err
		}
		entries, err := os.ReadDir(from)
		if err != nil {
			return err
		}
		for _, e := range entries {
			if err := copyTree(filepath.Join(from, e.Name()), filepath.Join(to, e.Name())); err != nil {
				return err
			}
		}
		return nil
	}
	data, err := os.ReadFile(from)
	if err != nil {
		return err
	}
	if err := os.WriteFile(to, data, st.Mode().Perm()); err != nil {
		return err
	}
	return os.Chmod(to, st.Mode().Perm())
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

// PlaceRelease puts the release unpacked in from in versions/<version>: copied into a hidden folder first and then
// renamed, so that a folder of `versions` is always a whole release. One there already is kept.
func PlaceRelease(l install.Layout, v, from string) (string, error) {
	dir := install.VersionDir(l, v)
	if selfupdate.WholeRelease(dir) {
		return dir, nil
	}
	if !selfupdate.WholeRelease(from) {
		return "", fmt.Errorf("%s has no release of gasho-hub beside it (%s): run gasho-hub install from what install.sh unpacked", from, install.Program)
	}
	if err := os.MkdirAll(l.Versions, 0o755); err != nil {
		return "", fmt.Errorf("%s: %v", l.Versions, errText(err))
	}
	staged := selfupdate.StagingDir(l, v)
	defer os.RemoveAll(staged)
	if err := os.Mkdir(staged, 0o755); err != nil {
		return "", fmt.Errorf("%s: %v", staged, errText(err))
	}
	// The release is gasho-hub, and gasho-plugin-host beside it from 4rtofl/Gasho.Hub#335 on (one before has none).
	for _, name := range []string{install.Program, install.PluginHost} {
		if name != install.Program && !install.IsFile(filepath.Join(from, name)) {
			continue
		}
		if err := copyTree(filepath.Join(from, name), filepath.Join(staged, name)); err != nil {
			return "", fmt.Errorf("%s: %v", filepath.Join(from, name), errText(err))
		}
	}
	return selfupdate.FinishVersion(l, v, staged)
}

// ---- ~/.local/bin and PATH ----

// BinDir is ~/.local/bin.
func BinDir(home string) string { return filepath.Join(home, ".local", "bin") }

// LinkBin links ~/.local/bin/gasho-hub to `current`'s gasho-hub (made aside and renamed over the link before). A file
// there that is no link is left as it is: taken is true then. It returns the link.
func LinkBin(l install.Layout, home string) (link string, taken bool, err error) {
	dir := BinDir(home)
	link = filepath.Join(dir, install.Program)
	target := install.BinaryIn(l.Current)
	if st, err := os.Lstat(link); err == nil {
		if st.Mode()&os.ModeSymlink == 0 {
			return link, true, nil
		}
		was, err := os.Readlink(link)
		if err != nil {
			return link, false, err
		}
		if was == target {
			return link, false, nil
		}
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return link, false, err
	}
	tmp := filepath.Join(dir, fmt.Sprintf(".%s.%d", install.Program, os.Getpid()))
	_ = os.Remove(tmp)
	if err := os.Symlink(target, tmp); err != nil {
		return link, false, err
	}
	return link, false, os.Rename(tmp, link)
}

// OnPath says whether dir is one of the folders of a PATH.
func OnPath(dir, path string) bool {
	for _, d := range strings.Split(path, ":") {
		if d != "" && filepath.Clean(strings.TrimRight(d, "/")) == filepath.Clean(dir) {
			return true
		}
	}
	return false
}

// bashLoginFiles are the files a login bash looks for, in its order. It reads the first one there, and none of the
// others.
var bashLoginFiles = []string{".bash_profile", ".bash_login", ".profile"}

// bashLoginFile is the one of bashLoginFiles for the line: the one that has it already, else the one bash reads.
// ~/.bash_profile is made only when none is there: beside the others, it would keep bash from reading them.
func bashLoginFile(home string) string {
	reads := ""
	for _, name := range bashLoginFiles {
		file := filepath.Join(home, name)
		if data, _ := os.ReadFile(file); hasLine(string(data)) {
			return file
		}
		if _, err := os.Stat(file); err == nil && reads == "" {
			reads = file
		}
	}
	if reads == "" {
		return filepath.Join(home, bashLoginFiles[0])
	}
	return reads
}

// RCFor is the shell's file that puts ~/.local/bin on PATH, and the line for it: by the name of the login shell
// ($SHELL).
func RCFor(home, shell, zdotdir string, macos bool) (string, string) {
	export := `export PATH="$HOME/.local/bin:$PATH"`
	switch filepath.Base(shell) {
	case "zsh":
		dir := home
		if zdotdir != "" {
			dir = zdotdir
		}
		return filepath.Join(dir, ".zshrc"), export
	case "bash":
		// Terminal on macOS starts a login shell, which does not read .bashrc.
		if macos {
			return bashLoginFile(home), export
		}
		return filepath.Join(home, ".bashrc"), export
	case "fish":
		return filepath.Join(home, ".config/fish/conf.d/gasho-hub.fish"), `fish_add_path "$HOME/.local/bin"`
	}
	return filepath.Join(home, ".profile"), export
}

// RCMark marks the line `gasho-hub install` adds, so that it is added once.
const RCMark = "# added by gasho-hub install"

func hasLine(text string) bool { return strings.Contains(text, RCMark) }

// AddLine adds line (with RCMark) at the end of file, unless it has it, and says whether it added it.
func AddLine(file, line string) (bool, error) {
	data, _ := os.ReadFile(file)
	text := string(data)
	if hasLine(text) {
		return false, nil
	}
	if err := os.MkdirAll(filepath.Dir(file), 0o755); err != nil {
		return false, err
	}
	gap := ""
	if text != "" && !strings.HasSuffix(text, "\n") {
		gap = "\n"
	}
	f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
	if err != nil {
		return false, err
	}
	_, err = fmt.Fprintf(f, "%s\n%s\n%s\n", gap, RCMark, line)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	return err == nil, err
}

// ---- the trial ----

// TrialEnd is how a trial ended.
type TrialEnd struct {
	Confirmed bool
	// Error is why it went back (not Confirmed), when it was recorded.
	Error *string
}

// TrialEndOf is how the trial of to, switched to from from at since, stands by the files of the layout: confirmed
// when `current` is to and no trial of it is on record (the version confirmed removes it), gone back when the record
// of what went back by itself says so since the switch. ok is false while it is on trial.
func TrialEndOf(l install.Layout, from, to string, since int64) (TrialEnd, bool) {
	if back, ok := selfupdate.ReadRecord(l.RollbackFile); ok && back.From == to && back.To == from && back.At >= since {
		return TrialEnd{Error: back.Error}, true
	}
	t, onTrial := selfupdate.ReadTrial(l.TrialFile)
	onTrial = onTrial && t.To == to
	if selfupdate.CurrentVersion(l) == to && !onTrial {
		return TrialEnd{Confirmed: true}, true
	}
	return TrialEnd{}, false
}

// WaitForTrial waits until the trial ends, or wait has gone by.
func WaitForTrial(l install.Layout, from, to string, since int64, wait time.Duration) (TrialEnd, bool) {
	until := time.Now().Add(wait)
	for {
		if end, ok := TrialEndOf(l, from, to, since); ok {
			return end, true
		}
		if !time.Now().Before(until) {
			return TrialEnd{}, false
		}
		time.Sleep(time.Second)
	}
}

// TrialWait is how long to wait for the trial: the trial itself, and time for the service manager to start each
// version and for the version before to start again when it goes back.
func TrialWait(trialMs int64) time.Duration {
	return time.Duration(max(trialMs, 0))*time.Millisecond + 120*time.Second
}

// Found is what is installed, as `gasho-hub install` finds it: nothing (its zero value), this version (This), another
// version (Other), which `current` links to and which is there to go back to, or one that serves the screen itself
// (ServedScreen), which is not gone back to.
type Found struct {
	This         bool
	Other        string
	ServedScreen string
}

// FoundIn is what is installed in l, for version.
func FoundIn(l install.Layout, v string) Found {
	switch c := selfupdate.CurrentVersion(l); {
	case c == v:
		return Found{This: true}
	case c != "" && install.ProgramIn(install.VersionDir(l, c), "node") != nil:
		if selfupdate.ServesScreen(c) {
			return Found{ServedScreen: c}
		}
		return Found{Other: c}
	}
	return Found{}
}

// ---- the commands ----

func noService() error {
	return fmt.Errorf("no service for %s; run the Gasho server with: gasho-hub start", osName())
}

// osName is the system as the Rust gasho-hub names it (std::env::consts::OS).
func osName() string {
	if runtime.GOOS == "darwin" {
		return "macos"
	}
	return runtime.GOOS
}

// ServiceText is the service's file that runs gasho-hub as how says.
func ServiceText(how install.Install, l install.Layout) (string, error) {
	home := install.HomeDir()
	node := service.Node()
	text, ok := service.Text(service.Input{
		Argv: install.ServiceArgv(how, node, l),
		Cwd:  home,
		Path: service.Path(node, os.Getenv("PATH")),
		Home: home,
	})
	if !ok {
		return "", noService()
	}
	return text, nil
}

func serviceFile() (string, error) {
	file, ok := service.File(install.HomeDir())
	if !ok {
		return "", noService()
	}
	return file, nil
}

// DatabaseCopier copies hub.db, opened read only (never migrated: the running Gasho server keeps it), into a file,
// with SQLite's VACUUM INTO. close ends it.
func DatabaseCopier(dbFile string) (copy selfupdate.CopyDB, close func(), err error) {
	ro, err := app.ReadOnly(dbFile)
	if err != nil {
		return nil, nil, err
	}
	return func(ctx context.Context, to string) error {
		return app.CopyFrom(ctx, ro, to)
	}, func() { _ = ro.Close() }, nil
}

// copierFor is DatabaseCopier when the database is there, else one that copies nothing.
func copierFor(dbFile string) (selfupdate.CopyDB, func(), error) {
	if _, err := os.Stat(dbFile); err != nil {
		return selfupdate.NoDB, func() {}, nil
	}
	return DatabaseCopier(dbFile)
}

func localHost(host string) string {
	switch host {
	case "0.0.0.0", "":
		return "127.0.0.1"
	case "::":
		return "::1"
	}
	return host
}

// waitListening says whether the Gasho server answers on its port, waiting up to wait for it.
func waitListening(cfg config.Config, wait time.Duration) bool {
	until := time.Now().Add(wait)
	address := net.JoinHostPort(localHost(cfg.Host), strconv.Itoa(cfg.Port))
	for {
		if c, err := net.DialTimeout("tcp", address, time.Second); err == nil {
			c.Close()
			return true
		}
		if !time.Now().Before(until) {
			return false
		}
		time.Sleep(500 * time.Millisecond)
	}
}

func linkAndPath(l install.Layout, home string) error {
	link, taken, err := LinkBin(l, home)
	if err != nil {
		return fmt.Errorf("%s: %v", BinDir(home), errText(err))
	}
	if taken {
		fmt.Printf("left %s as it is (it is not a link); run %s instead\n", link, install.BinaryIn(l.Current))
	} else {
		fmt.Printf("linked %s to %s\n", link, install.BinaryIn(l.Current))
	}
	bin := BinDir(home)
	if !OnPath(bin, os.Getenv("PATH")) {
		rc, line := RCFor(home, os.Getenv("SHELL"), os.Getenv("ZDOTDIR"), runtime.GOOS == "darwin")
		switch added, err := AddLine(rc, line); {
		case err != nil:
			fmt.Printf("could not add %s to PATH in %s: %v\n", bin, rc, errText(err))
		case added:
			fmt.Printf("added %s to PATH in %s\n", bin, rc)
		default:
			fmt.Printf("%s puts %s on PATH already\n", rc, bin)
		}
		fmt.Printf("open a new shell to use gasho-hub (or run: %s)\n", line)
	}
	return nil
}

// keepDB copies the database there now (a Gasho server run before) to hub.db.before-<version>, before v migrates it.
func keepDB(ctx context.Context, dbFile, v string, copyDB selfupdate.CopyDB) error {
	if _, err := os.Stat(dbFile); err != nil {
		return nil
	}
	copy := selfupdate.DBCopyBefore(dbFile, v)
	selfupdate.RemoveDB(copy)
	if err := copyDB(ctx, copy); err != nil {
		return err
	}
	fmt.Printf("kept the database as it is now in %s\n", copy)
	return nil
}

// putBack makes the service's file what it was, as read before it was written: gone when it was not there.
func putBack(file string, old []byte, oldErr error) {
	switch {
	case oldErr == nil:
		_ = os.WriteFile(file, old, 0o644)
	case errors.Is(oldErr, fs.ErrNotExist):
		_ = os.Remove(file)
	}
}

// unfinishedSwitch is the version that v, which `current` links to, was switched to from, when that switch is to be done
// again: v is on trial, and it was not started since (an install was cut off; the version before may run still), or it
// does not run (active) any more.
func unfinishedSwitch(l install.Layout, v string, active bool) (from string, ok bool) {
	t, onTrial := selfupdate.ReadTrial(l.TrialFile)
	if !onTrial || t.To != v || (active && t.Starts > 0) || !selfupdate.Startable(l, t.From) {
		return "", false
	}
	return t.From, true
}

// sayPortInUse says that the service is set up but not started, and how to start it.
func sayPortInUse(cfg config.Config, file string, uid int) {
	fmt.Printf("port %d is in use (the Gasho server running now?): the service is set up but not started.\n", cfg.Port)
	fmt.Printf("stop that Gasho server, then: %s\n", service.StartLater(file, uid))
}

// Install is `install` (see the package's doc): run from what install.sh unpacked. It returns how it ends; an error
// when the release cannot be put in place or checked, or the service cannot be set up (`current` and the service's file
// are as they were then, so that the next install starts the service).
func Install(args []string, l install.Layout) (int, error) {
	if len(args) > 0 {
		return 0, fmt.Errorf("unknown argument: %s\nusage: gasho-hub install", args[0])
	}
	ctx := context.Background()
	v := version.Version
	file, err := serviceFile()
	if err != nil {
		return 0, err
	}
	home := install.HomeDir()
	cfg, err := config.FromEnv()
	if err != nil {
		return 0, err
	}
	from := filepath.Dir(install.ThisProgram())
	found := FoundIn(l, v)

	fmt.Printf("installing gasho-hub %s in %s\n", v, l.Versions)
	node := service.Node()
	dir, err := PlaceRelease(l, v, from)
	if err != nil {
		return 0, err
	}
	copyDB, closeDB, err := copierFor(cfg.DBFile)
	if err != nil {
		return 0, err
	}
	defer closeDB()
	if err := selfupdate.CheckVersion(ctx, dir, v, node, cfg.DBFile, l.Root, copyDB); err != nil {
		return 0, err
	}
	if err := linkAndPath(l, home); err != nil {
		return 0, err
	}
	text, err := ServiceText(install.Managed(v), l)
	if err != nil {
		return 0, err
	}
	uid := service.UID()
	code := 0
	// Of the service of this version, when it is installed already: whether it runs, and may be started.
	active, start := false, false
	again := false
	if found.This {
		active = service.Active()
		start = active || !service.PortInUse(cfg.Host, cfg.Port)
		if from, ok := unfinishedSwitch(l, v, active); ok && start {
			if selfupdate.ServesScreen(from) {
				found = Found{ServedScreen: from}
			} else {
				found, again = Found{Other: from}, true
			}
		}
	}
	switch {
	case found.This:
		old, oldErr := os.ReadFile(file)
		changed, err := service.WriteFile(file, text)
		if err != nil {
			return 0, err
		}
		if active && !changed {
			fmt.Printf("gasho-hub %s is installed already\n", v)
			break
		}
		if err := service.RunSteps(service.ActivateCommands(file, uid, start)); err != nil {
			if !changed {
				return 0, fmt.Errorf("could not start the service; run the install again once it can start: %v", err)
			}
			putBack(file, old, oldErr)
			if oldErr == nil {
				// It may have been stopped to be started again.
				_ = service.RunSteps(service.ActivateCommands(file, uid, start))
			}
			return 0, fmt.Errorf("could not restart the service, so its file is as it was; run the install again once it can start: %v", err)
		}
		switch {
		case active:
			fmt.Printf("gasho-hub %s was installed already; restarted it with the service's file written again\n", v)
		case start:
			fmt.Printf("gasho-hub %s was installed already, but did not run; started it\n", v)
			if waitListening(cfg, 15*time.Second) {
				fmt.Printf("it answers on port %d\n", cfg.Port)
			}
		default:
			fmt.Printf("gasho-hub %s is installed already\n", v)
			sayPortInUse(cfg, file, uid)
		}
	case found.Other != "":
		before := found.Other
		// Again, it was kept before the switch; this version may have migrated the database since.
		if !again {
			if err := keepDB(ctx, cfg.DBFile, v, copyDB); err != nil {
				return 0, err
			}
		}
		old, oldErr := os.ReadFile(file)
		if _, err := service.WriteFile(file, text); err != nil {
			return 0, err
		}
		since := selfupdate.NowMs()
		if err := selfupdate.BeginTrial(l, before, v, since); err != nil {
			return 0, err
		}
		fmt.Printf("switching from gasho-hub %s to %s\n", before, v)
		if err := service.RunSteps(service.ActivateCommands(file, uid, true)); err != nil {
			// Back as it was: the version before, and its service's file.
			_ = selfupdate.SwitchTo(l, before)
			_ = os.Remove(l.TrialFile)
			if oldErr == nil {
				_ = os.WriteFile(file, old, 0o644)
			}
			_ = service.RunSteps(service.ActivateCommands(file, uid, true))
			return 0, fmt.Errorf("could not restart the service, so gasho-hub %s stays: %v", before, err)
		}
		trialMs := selfupdate.TrialMsFromEnv()
		wait := TrialWait(trialMs)
		fmt.Printf("waiting for gasho-hub %s to start and be confirmed (its trial takes %d s; up to %d s)\n", v, trialMs/1000, int64(wait.Seconds()))
		end, ended := WaitForTrial(l, before, v, since, wait)
		switch {
		case ended && end.Confirmed:
			fmt.Printf("gasho-hub %s runs and is confirmed\n", v)
		case ended:
			why := "no reason recorded"
			if end.Error != nil {
				why = *end.Error
			}
			fmt.Printf("gasho-hub %s did not start well, so it went back to %s: %s\n", v, before, why)
			fmt.Printf("see the log: %s\n", service.LogHint(home))
			waitListening(cfg, 30*time.Second)
			code = ExitRolledBack
		default:
			fmt.Printf("gasho-hub %s is not confirmed yet; it goes back to %s by itself if it does not start well. See the log: %s\n", v, before, service.LogHint(home))
			code = ExitUnsettled
		}
	default:
		// A database already there (a Gasho server run before, from a clone or by hand): kept as it is before this
		// version migrates it.
		if err := keepDB(ctx, cfg.DBFile, v, copyDB); err != nil {
			return 0, err
		}
		old, oldErr := os.ReadFile(file)
		target, targetErr := os.Readlink(l.Current)
		if _, err := service.WriteFile(file, text); err != nil {
			return 0, err
		}
		if err := selfupdate.SwitchTo(l, v); err != nil {
			putBack(file, old, oldErr)
			return 0, fmt.Errorf("%s: %v", l.Current, errText(err))
		}
		start := !service.PortInUse(cfg.Host, cfg.Port)
		if found.ServedScreen != "" {
			// Its service may be what has the port: started again, it runs this version.
			start = start || service.Active()
			// Of its own update to this version: this one would go back to it.
			_ = os.Remove(l.TrialFile)
			fmt.Printf("replacing gasho-hub %s, which serves the screen itself, with %s (it is not gone back to)\n", found.ServedScreen, v)
		}
		if err := service.RunSteps(service.ActivateCommands(file, uid, start)); err != nil {
			putBack(file, old, oldErr)
			_ = os.Remove(l.Current)
			if targetErr == nil {
				_ = os.Symlink(target, l.Current)
			}
			if found.ServedScreen != "" {
				// It may have been stopped to be started again.
				_ = service.RunSteps(service.ActivateCommands(file, uid, start))
			}
			return 0, fmt.Errorf("could not start the service, so gasho-hub %s is not installed; run the install again once it can start: %v", v, err)
		}
		if start {
			fmt.Printf("gasho-hub %s runs as a service\n", v)
			if waitListening(cfg, 15*time.Second) {
				fmt.Printf("it answers on port %d\n", cfg.Port)
			}
		} else {
			sayPortInUse(cfg, file, uid)
		}
	}
	service.LingerHint()
	return code, nil
}

// ServiceInstall is `service install`: it writes the service's file again for the version installed (`current`, as
// `gasho-hub install` set it up) or, built from a clone, for this program, and has the service manager enable it and
// (re)start the Gasho server with it, unless another Gasho server holds the port. It installs nothing: install.sh
// does.
func ServiceInstall(i install.Install, l install.Layout) error {
	file, err := serviceFile()
	if err != nil {
		return err
	}
	how := i
	if i.Managed {
		if c := selfupdate.CurrentVersion(l); c != "" {
			how = install.Managed(c)
		}
	}
	text, err := ServiceText(how, l)
	if err != nil {
		return err
	}
	if _, err := service.WriteFile(file, text); err != nil {
		return err
	}
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	uid := service.UID()
	start := service.Active() || !service.PortInUse(cfg.Host, cfg.Port)
	if err := service.RunSteps(service.ActivateCommands(file, uid, start)); err != nil {
		return err
	}
	what := "gasho-hub runs as a service (from this clone)"
	if how.Managed {
		what = fmt.Sprintf("gasho-hub %s runs as a service; Gasho can update it from now on", how.Version)
	}
	if start {
		fmt.Println(what)
	} else {
		sayPortInUse(cfg, file, uid)
	}
	service.LingerHint()
	return nil
}

// ServicePrint is `service print`: the service's file for this install.
func ServicePrint(i install.Install, l install.Layout) (string, error) {
	return ServiceText(i, l)
}

// ServiceUse is `service use <version>`: from a shell, it switches to another version (installing a 1.x when it is not
// there), on trial as an update is, and restarts the service. The way back when the screen cannot be opened. Not to a
// version from before 1.2.0, which serves the screen itself.
func ServiceUse(args []string, l install.Layout) error {
	v := ""
	if len(args) > 0 {
		v = args[0]
	}
	if !install.IsVersion(v) {
		return errors.New("usage: gasho-hub service use <x.y.z>")
	}
	if selfupdate.ServesScreen(v) {
		return selfupdate.NotGoneBackTo(v)
	}
	from := selfupdate.CurrentVersion(l)
	if from == "" {
		return fmt.Errorf("no version is installed in %s yet: install it with %s", l.Versions, install.InstallCommand())
	}
	if from == v {
		fmt.Printf("%s is in use already\n", v)
		return nil
	}
	ctx := context.Background()
	cfg, err := config.FromEnv()
	if err != nil {
		return err
	}
	node := service.Node()
	dir, isNew, err := selfupdate.InstallVersion(ctx, l, v, node, install.ReleasesBase())
	if err != nil {
		return err
	}
	copyDB, closeDB, err := copierFor(cfg.DBFile)
	if err != nil {
		return err
	}
	defer closeDB()
	checked := func() error {
		if install.Executable(install.BinaryIn(dir)) {
			file, err := serviceFile()
			if err != nil {
				return err
			}
			text, _ := os.ReadFile(file)
			if !service.RunsScript(string(text), l) {
				return fmt.Errorf("%s does not start a Go version: run %s first", file, install.InstallCommand())
			}
		}
		return selfupdate.CheckVersion(ctx, dir, v, node, cfg.DBFile, l.Root, copyDB)
	}()
	if checked != nil {
		if isNew {
			_ = os.RemoveAll(dir)
		}
		return checked
	}
	if _, err := os.Stat(cfg.DBFile); err == nil {
		copy := selfupdate.DBCopyBefore(cfg.DBFile, v)
		selfupdate.RemoveDB(copy)
		if err := copyDB(ctx, copy); err != nil {
			return err
		}
	}
	if err := selfupdate.BeginTrial(l, from, v, selfupdate.NowMs()); err != nil {
		return err
	}
	fmt.Printf("switched %s -> %s (on trial)\n", from, v)
	return service.RunSteps([]service.Step{{Argv: service.RestartCommand(service.UID())}})
}
