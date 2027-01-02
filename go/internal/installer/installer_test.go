// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

// src/installer.rs's tests of the Rust gasho-hub.
package installer

import (
	"fmt"
	"net"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

func must(t *testing.T, err error) {
	t.Helper()
	if err != nil {
		t.Fatal(err)
	}
}

func release(t *testing.T, dir, says string) {
	t.Helper()
	must(t, os.MkdirAll(dir, 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "gasho-hub"), []byte("#!/bin/sh\necho "+says+"\n"), 0o755))
}

func names(t *testing.T, dir string) []string {
	entries, err := os.ReadDir(dir)
	must(t, err)
	var n []string
	for _, e := range entries {
		n = append(n, e.Name())
	}
	return n
}

func TestAReleaseIsPutInItsFolderWholeAndOneThereIsKept(t *testing.T) {
	tmp := t.TempDir()
	l := install.LayoutIn(filepath.Join(tmp, "hub"))
	unpacked := filepath.Join(tmp, "unpacked")
	release(t, unpacked, "1.0.0")
	dir, err := PlaceRelease(l, "1.0.0", unpacked)
	must(t, err)
	if !selfupdate.WholeRelease(dir) {
		t.Error("not whole")
	}
	if got := names(t, l.Versions); !reflect.DeepEqual(got, []string{"1.0.0"}) {
		t.Error(got)
	}
	// The mode of gasho-hub is kept.
	if !install.Executable(install.BinaryIn(dir)) {
		t.Error("gasho-hub may not be run")
	}
	// Not whole: refused, and nothing is left.
	half := filepath.Join(tmp, "half")
	must(t, os.MkdirAll(half, 0o755))
	must(t, os.WriteFile(filepath.Join(half, "gasho-hub"), nil, 0o644))
	if _, err := PlaceRelease(l, "1.0.1", half); err == nil {
		t.Error("a release that is not whole was put in place")
	}
	if got := names(t, l.Versions); len(got) != 1 {
		t.Error(got)
	}
}

// gasho-plugin-host, beside gasho-hub in a release from 4rtofl/Gasho.Hub#335 on (it runs the plugins' hub parts), is
// put in the version's folder with it; a release without one (older, or built from a clone) is put in all the same.
func TestGashoPluginHostIsPutInTheVersionsFolderWithGashoHub(t *testing.T) {
	tmp := t.TempDir()
	l := install.LayoutIn(filepath.Join(tmp, "hub"))
	unpacked := filepath.Join(tmp, "unpacked")
	release(t, unpacked, "1.0.0")
	must(t, os.WriteFile(filepath.Join(unpacked, install.PluginHost), []byte("#!/bin/sh\n"), 0o755))
	dir, err := PlaceRelease(l, "1.0.0", unpacked)
	must(t, err)
	if !install.Executable(install.PluginHostIn(dir)) || filepath.Base(install.PluginHostIn(dir)) != "gasho-plugin-host" {
		t.Errorf("gasho-plugin-host is not in %s", dir)
	}
	without := filepath.Join(tmp, "without")
	release(t, without, "1.0.1")
	dir, err = PlaceRelease(l, "1.0.1", without)
	must(t, err)
	if _, err := os.Stat(install.PluginHostIn(dir)); !os.IsNotExist(err) {
		t.Errorf("gasho-plugin-host in %s: %v", dir, err)
	}
}

func TestWhatIsInstalledAndHowATrialEnds(t *testing.T) {
	l := install.LayoutIn(filepath.Join(t.TempDir(), "hub"))
	if got := FoundIn(l, "1.0.0"); got != (Found{}) {
		t.Error(got)
	}
	// The TypeScript one.
	ts := install.CLIIn(install.VersionDir(l, "0.28.1"))
	must(t, os.MkdirAll(filepath.Dir(ts), 0o755))
	must(t, os.WriteFile(ts, nil, 0o644))
	must(t, selfupdate.SwitchTo(l, "0.28.1"))
	if got := FoundIn(l, "1.0.0"); got != (Found{ServedScreen: "0.28.1"}) {
		t.Error(got)
	}
	for v, want := range map[string]Found{"1.1.0": {ServedScreen: "1.1.0"}, "1.2.0": {Other: "1.2.0"}} {
		release(t, install.VersionDir(l, v), v)
		must(t, selfupdate.SwitchTo(l, v))
		if got := FoundIn(l, "1.3.0"); got != want {
			t.Error(v, got)
		}
	}
	must(t, selfupdate.SwitchTo(l, "0.28.1"))
	release(t, install.VersionDir(l, "1.0.0"), "1.0.0")
	must(t, selfupdate.BeginTrial(l, "0.28.1", "1.0.0", 100))
	if got := FoundIn(l, "1.0.0"); got != (Found{This: true}) {
		t.Error(got)
	}
	if end, ok := TrialEndOf(l, "0.28.1", "1.0.0", 100); ok {
		t.Error(end)
	}
	// Gone back.
	must(t, selfupdate.SwitchTo(l, "0.28.1"))
	must(t, os.WriteFile(l.RollbackFile, []byte(`{"from":"1.0.0","to":"0.28.1","error":"boom","at":150}`), 0o644))
	end, ok := TrialEndOf(l, "0.28.1", "1.0.0", 100)
	if !ok || end.Confirmed || end.Error == nil || *end.Error != "boom" {
		t.Error(end, ok)
	}
	// One that went back before this switch does not count; a confirmed trial is gone from the record.
	if end, ok := TrialEndOf(l, "0.28.1", "1.0.0", 200); ok {
		t.Error(end)
	}
	must(t, selfupdate.SwitchTo(l, "1.0.0"))
	must(t, os.Remove(l.TrialFile))
	if end, ok := TrialEndOf(l, "0.28.1", "1.0.0", 200); !ok || !end.Confirmed {
		t.Error(end, ok)
	}
}

func TestTheLinkInLocalBinAndTheLineForPath(t *testing.T) {
	tmp := t.TempDir()
	l := install.LayoutIn(filepath.Join(tmp, "hub"))
	home := filepath.Join(tmp, "home")
	link, taken, err := LinkBin(l, home)
	must(t, err)
	if link != filepath.Join(home, ".local/bin/gasho-hub") || taken {
		t.Error(link, taken)
	}
	target, err := os.Readlink(link)
	must(t, err)
	if target != filepath.Join(l.Current, "gasho-hub") {
		t.Error(target)
	}
	// Again: the same link.
	if again, taken, err := LinkBin(l, home); err != nil || again != link || taken {
		t.Error(again, taken, err)
	}
	if !OnPath(filepath.Join(home, ".local/bin"), "/usr/bin:"+home+"/.local/bin/") {
		t.Error("not on PATH")
	}
	rc, line := RCFor(home, "/bin/zsh", "", false)
	if rc != filepath.Join(home, ".zshrc") {
		t.Error(rc)
	}
	if added, err := AddLine(rc, line); err != nil || !added {
		t.Error(added, err)
	}
	if added, err := AddLine(rc, line); err != nil || added {
		t.Error(added, err)
	}
	if rc, _ := RCFor(home, "/bin/bash", "", true); rc != filepath.Join(home, ".bash_profile") {
		t.Error(rc)
	}
	if rc, _ := RCFor(home, "/usr/bin/fish", "", false); rc != filepath.Join(home, ".config/fish/conf.d/gasho-hub.fish") {
		t.Error(rc)
	}
	// A file there that is no link is left as it is.
	must(t, os.Remove(link))
	must(t, os.WriteFile(link, []byte("mine"), 0o755))
	if _, taken, err := LinkBin(l, home); err != nil || !taken {
		t.Error(taken, err)
	}
}

func TestOnMacOSTheLineGoesToTheFileALoginBashReads(t *testing.T) {
	homeWith := func(files ...string) string {
		home := t.TempDir()
		for _, name := range files {
			must(t, os.WriteFile(filepath.Join(home, name), []byte("export FOO=1\n"), 0o644))
		}
		return home
	}
	// ~/.profile alone: a new ~/.bash_profile would keep bash from reading it.
	home := homeWith(".profile")
	profile := filepath.Join(home, ".profile")
	rc, line := RCFor(home, "/bin/bash", "", true)
	if rc != profile {
		t.Error(rc)
	}
	if added, err := AddLine(rc, line); err != nil || !added {
		t.Error(added, err)
	}
	if _, err := os.Stat(filepath.Join(home, ".bash_profile")); !os.IsNotExist(err) {
		t.Error(".bash_profile was made", err)
	}
	text, err := os.ReadFile(profile)
	must(t, err)
	if string(text) != "export FOO=1\n\n"+RCMark+"\n"+line+"\n" {
		t.Errorf("%q", text)
	}
	// The line stays the only one when a file that bash reads first is made after it.
	must(t, os.WriteFile(filepath.Join(home, ".bash_profile"), []byte(". ~/.profile\n"), 0o644))
	rc, line = RCFor(home, "/bin/bash", "", true)
	if rc != profile {
		t.Error(rc)
	}
	if added, err := AddLine(rc, line); err != nil || added {
		t.Error(added, err)
	}

	for _, c := range []struct {
		there []string
		read  string
	}{
		{[]string{".bash_login", ".profile"}, ".bash_login"},
		{[]string{".bash_profile", ".profile"}, ".bash_profile"},
		{[]string{".bash_profile", ".bash_login", ".profile"}, ".bash_profile"},
		{nil, ".bash_profile"},
	} {
		home := homeWith(c.there...)
		if rc, _ := RCFor(home, "/bin/bash", "", true); rc != filepath.Join(home, c.read) {
			t.Error(c.there, rc)
		}
	}
	// Elsewhere what is in the home does not matter.
	home = homeWith(".profile")
	for _, c := range []struct {
		shell string
		macos bool
		file  string
	}{{"/bin/bash", false, ".bashrc"}, {"/bin/zsh", true, ".zshrc"}} {
		if rc, _ := RCFor(home, c.shell, "", c.macos); rc != filepath.Join(home, c.file) {
			t.Error(c.shell, rc)
		}
	}
}

// serviceManager stands in for launchctl and systemctl: it writes down what it is told, with the first line of the
// service's file then, and keeps whether the service runs, and whether it is disabled (launchd starts none that is). It
// cannot start the service while the file `broken` is there.
const serviceManager = `#!/bin/sh
line= runs= disabled=
[ ! -e "$TEST_SERVICE" ] || read -r line <"$TEST_SERVICE"
[ ! -e "$TEST_RUNS" ] || read -r runs <"$TEST_RUNS"
[ ! -e "$TEST_DISABLED" ] || read -r disabled <"$TEST_DISABLED"
echo "$* ($line)" >>"$TEST_TOLD"
case "$1 $2" in
  print* | "--user is-active") [ "$runs" = yes ] ;;
  enable* | "--user enable") echo no >"$TEST_DISABLED" ;;
  bootout*) echo no >"$TEST_RUNS" ;;
  bootstrap* | "--user restart")
    echo no >"$TEST_RUNS"
    [ ! -e "$TEST_BROKEN" ] || exit 1
    [ "$1 $disabled" != "bootstrap yes" ] || exit 5
    echo yes >"$TEST_RUNS"
    ;;
esac
`

// machine is a home for Install to run in, with this version's release in its folder already (Install keeps it).
type machine struct {
	l                                     install.Layout
	service, told, broken, runs, disabled string
	port                                  int
}

// newMachine makes one. PATH has nothing but the stand-ins, so that the service of whoever runs the tests is out of
// reach.
func newMachine(t *testing.T) machine {
	t.Helper()
	tmp := t.TempDir()
	home, bin := filepath.Join(tmp, "home"), filepath.Join(tmp, "bin")
	free, err := net.Listen("tcp", "127.0.0.1:0")
	must(t, err)
	port := free.Addr().(*net.TCPAddr).Port
	must(t, free.Close())
	m := machine{
		l: install.LayoutIn(filepath.Join(tmp, "hub")), port: port, told: filepath.Join(tmp, "told"),
		broken: filepath.Join(tmp, "broken"), runs: filepath.Join(tmp, "runs"), disabled: filepath.Join(tmp, "disabled"),
	}
	must(t, os.MkdirAll(bin, 0o755))
	for name, script := range map[string]string{"launchctl": serviceManager, "systemctl": serviceManager, "sleep": "#!/bin/sh\n"} {
		must(t, os.WriteFile(filepath.Join(bin, name), []byte(script), 0o755))
	}
	for k, v := range map[string]string{
		"HOME": home, "PATH": bin, "SHELL": "/bin/sh", "XDG_CONFIG_HOME": "", "GASHO_DB": filepath.Join(tmp, "hub.db"),
		"GASHO_HUB_HOST": "127.0.0.1", "GASHO_HUB_PORT": strconv.Itoa(port),
	} {
		t.Setenv(k, v)
	}
	m.service, err = serviceFile()
	must(t, err)
	t.Setenv("TEST_SERVICE", m.service)
	t.Setenv("TEST_TOLD", m.told)
	t.Setenv("TEST_BROKEN", m.broken)
	t.Setenv("TEST_RUNS", m.runs)
	t.Setenv("TEST_DISABLED", m.disabled)
	must(t, os.MkdirAll(filepath.Dir(m.service), 0o755))
	release(t, install.VersionDir(m.l, version.Version), version.Version)
	return m
}

// starts is what the service manager was told to start the service with, by the first line of the service's file.
func (m machine) starts() []string {
	told, _ := os.ReadFile(m.told)
	var with []string
	for _, line := range strings.Split(string(told), "\n") {
		if strings.HasPrefix(line, "bootstrap ") || strings.HasPrefix(line, "--user restart ") {
			with = append(with, line[strings.Index(line, "(")+1:len(line)-1])
		}
	}
	return with
}

// changes is what the service manager was told but for asking whether the service runs.
func (m machine) changes() []string {
	told, _ := os.ReadFile(m.told)
	var changes []string
	for _, line := range strings.Split(strings.TrimSpace(string(told)), "\n") {
		if line != "" && !strings.HasPrefix(line, "print ") && !strings.HasPrefix(line, "--user is-active ") {
			changes = append(changes, line)
		}
	}
	return changes
}

// serviceRuns says whether the service manager runs the service.
func (m machine) serviceRuns() bool {
	runs, _ := os.ReadFile(m.runs)
	return string(runs) == "yes\n"
}

// set writes yes or no in a file the service manager keeps (runs, disabled).
func set(t *testing.T, file string, yes bool) {
	t.Helper()
	text := "no\n"
	if yes {
		text = "yes\n"
	}
	must(t, os.WriteFile(file, []byte(text), 0o644))
}

// installed makes it a machine with this version installed: `current` links to it, and the service's file is its own,
// which it returns.
func (m machine) installed(t *testing.T) string {
	t.Helper()
	must(t, selfupdate.SwitchTo(m.l, version.Version))
	text, err := ServiceText(install.Managed(version.Version), m.l)
	must(t, err)
	must(t, os.WriteFile(m.service, []byte(text), 0o644))
	return text
}

// switchedFrom puts the trial of this version on record, switched to from from and started starts times.
func (m machine) switchedFrom(t *testing.T, from string, starts int) {
	t.Helper()
	release(t, install.VersionDir(m.l, from), from)
	trial := fmt.Sprintf(`{"from":%q,"to":%q,"at":1,"starts":%d}`, from, version.Version, starts)
	must(t, os.WriteFile(m.l.TrialFile, []byte(trial), 0o644))
}

// hold takes the port, as another program (or the service that runs) does, until what it returns is called.
func (m machine) hold(t *testing.T) (free func()) {
	t.Helper()
	l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.port)))
	must(t, err)
	t.Cleanup(func() { l.Close() })
	return func() { l.Close() }
}

// printed is what f prints.
func printed(t *testing.T, f func()) string {
	t.Helper()
	out, err := os.Create(filepath.Join(t.TempDir(), "out"))
	must(t, err)
	defer out.Close()
	was := os.Stdout
	os.Stdout = out
	defer func() { os.Stdout = was }()
	f()
	text, err := os.ReadFile(out.Name())
	must(t, err)
	return string(text)
}

// stands is what `current` links to and what the service's file says ("none" for one that is not there).
func (m machine) stands(t *testing.T) [2]string {
	t.Helper()
	current, err := os.Readlink(m.l.Current)
	if os.IsNotExist(err) {
		current, err = "none", nil
	}
	must(t, err)
	text, err := os.ReadFile(m.service)
	if os.IsNotExist(err) {
		text, err = []byte("none"), nil
	}
	must(t, err)
	return [2]string{current, string(text)}
}

// answerOnceStarted takes the port once the service is started, as the Gasho server would: Install waits for it.
func (m machine) answerOnceStarted(t *testing.T) {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	go func() {
		for len(m.starts()) == 0 {
			select {
			case <-done:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		if l, err := net.Listen("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(m.port))); err == nil {
			<-done
			l.Close()
		}
	}()
}

// An install that could not start the service leaves `current` and the service's file as they were, and the next one,
// with the release in its folder already, starts it (4rtofl/Gasho.Epic#1604).
func TestAnInstallThatCouldNotStartTheServiceIsUndoneAndTheNextOneStartsIt(t *testing.T) {
	for name, before := range map[string]func(t *testing.T, m machine){
		"nothing there before": func(*testing.T, machine) {},
		"a service's file, and a current whose version is gone": func(t *testing.T, m machine) {
			must(t, os.WriteFile(m.service, []byte("old\n"), 0o644))
			must(t, os.Symlink("versions/0.9.0", m.l.Current))
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			before(t, m)
			was := m.stands(t)
			must(t, os.WriteFile(m.broken, nil, 0o644))
			if code, err := Install(nil, m.l); err == nil {
				t.Fatalf("ended with %d and no error", code)
			}
			if len(m.starts()) == 0 {
				t.Fatal("the service manager was not told to start the service")
			}
			if got := m.stands(t); got != was {
				t.Errorf("left %q, not %q as before", got, was)
			}
			if !selfupdate.WholeRelease(install.VersionDir(m.l, version.Version)) {
				t.Error("the release is gone from its folder")
			}

			must(t, os.Remove(m.broken))
			must(t, os.Remove(m.told))
			m.answerOnceStarted(t)
			if code, err := Install(nil, m.l); err != nil || code != 0 {
				t.Fatal(code, err)
			}
			if len(m.starts()) != 1 {
				t.Errorf("started %d times", len(m.starts()))
			}
			text, err := ServiceText(install.Managed(version.Version), m.l)
			must(t, err)
			if got := m.stands(t); got != [2]string{"versions/" + version.Version, text} {
				t.Errorf("installed: %q", got)
			}
		})
	}
}

func TestAnInstallOfTheVersionInstalledAlreadyRestartsItOnlyForAnotherServicesFile(t *testing.T) {
	m := newMachine(t)
	text := m.installed(t)
	set(t, m.runs, true)
	for _, trial := range []bool{true, false} {
		if trial {
			m.switchedFrom(t, "1.2.0", 1)
		} else {
			must(t, os.Remove(m.l.TrialFile))
		}
		if code, err := Install(nil, m.l); err != nil || code != 0 {
			t.Fatal(code, err)
		}
		if told := m.changes(); told != nil {
			t.Errorf("the same file, the service runs (on trial: %v), and the service manager was told: %q", trial, told)
		}
	}

	// Another file, and it cannot be restarted with the new one: the old one is back, and tried.
	must(t, os.WriteFile(m.service, []byte("old\n"), 0o644))
	was := m.stands(t)
	must(t, os.WriteFile(m.broken, nil, 0o644))
	if code, err := Install(nil, m.l); err == nil {
		t.Fatalf("ended with %d and no error", code)
	}
	if got := m.stands(t); got != was {
		t.Errorf("left %q, not %q as before", got, was)
	}
	if with := m.starts(); len(with) == 0 || with[len(with)-1] != "old" {
		t.Errorf("not started again with the old file: %q", with)
	}

	// Again, once it can be: restarted.
	must(t, os.Remove(m.broken))
	must(t, os.Remove(m.told))
	m.answerOnceStarted(t)
	if code, err := Install(nil, m.l); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if len(m.starts()) != 1 {
		t.Errorf("started %d times", len(m.starts()))
	}
	if got := m.stands(t); got != [2]string{"versions/" + version.Version, text} {
		t.Errorf("installed: %q", got)
	}
}

// confirmOnceStarted ends the trial once the service is started, as this version does when all is well, and gives the
// trial it was started on.
func (m machine) confirmOnceStarted(t *testing.T) <-chan selfupdate.Trial {
	done := make(chan struct{})
	t.Cleanup(func() { close(done) })
	started := make(chan selfupdate.Trial, 1)
	go func() {
		for len(m.starts()) == 0 {
			select {
			case <-done:
				return
			case <-time.After(10 * time.Millisecond):
			}
		}
		trial, _ := selfupdate.ReadTrial(m.l.TrialFile)
		_ = os.Remove(m.l.TrialFile)
		started <- trial
	}()
	return started
}

// An install of another version cut off after it switched `current` leaves that version on trial and not running:
// nothing runs (launchd had let the version before go), or the version before still does (systemd had not been told to
// restart). The next install does the switch again, and waits for the trial (4rtofl/Gasho.Epic#1629).
func TestAnInstallCutOffAfterTheSwitchIsDoneByTheNextOne(t *testing.T) {
	for name, c := range map[string]struct {
		runs   bool
		starts int
	}{
		"nothing runs":                  {false, 0},
		"the version before still runs": {true, 0},
		"it was started, and ended":     {false, 1},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			m.installed(t)
			m.switchedFrom(t, "1.2.0", c.starts)
			set(t, m.runs, c.runs)
			if c.runs {
				m.hold(t)
			}
			// The database, and its copy from before this version was first started.
			db := os.Getenv("GASHO_DB")
			copy := selfupdate.DBCopyBefore(db, version.Version)
			must(t, os.WriteFile(db, nil, 0o644))
			must(t, os.WriteFile(copy, []byte("before"), 0o644))
			was := m.stands(t)
			started := m.confirmOnceStarted(t)
			var code int
			var err error
			said := printed(t, func() { code, err = Install(nil, m.l) })
			if err != nil || code != 0 {
				t.Fatal(code, err)
			}
			if len(m.starts()) != 1 || !m.serviceRuns() {
				t.Fatalf("started %d times; it said:\n%s", len(m.starts()), said)
			}
			if trial := <-started; trial.From != "1.2.0" || trial.To != version.Version || trial.Starts != 0 {
				t.Errorf("started on the trial %+v", trial)
			}
			if !strings.Contains(said, version.Version+" runs and is confirmed") {
				t.Errorf("it said:\n%s", said)
			}
			if got := m.stands(t); got != was {
				t.Errorf("installed: %q, not %q", got, was)
			}
			if kept, _ := os.ReadFile(copy); string(kept) != "before" {
				t.Errorf("the copy of the database from before the switch is now %q", kept)
			}
		})
	}
}

// A version from before 1.2.0 serves the screen itself, and this one has none to take over from it with, on trial: an
// install puts this one in its place, with no way back by itself (4rtofl/Gasho.Epic#1020). The database is kept as it was.
func TestAnInstallOverAVersionThatServesTheScreenItselfIsNotATrialOfIt(t *testing.T) {
	for name, before := range map[string]func(t *testing.T, m machine){
		"it runs, on the port of this one": func(t *testing.T, m machine) {
			release(t, install.VersionDir(m.l, "1.1.0"), "1.1.0")
			must(t, selfupdate.SwitchTo(m.l, "1.1.0"))
			must(t, os.WriteFile(m.service, []byte("the service of 1.1.0\n"), 0o644))
			set(t, m.runs, true)
			m.hold(t)
		},
		"an update to this one, from the screen, was cut off": func(t *testing.T, m machine) {
			m.installed(t)
			m.switchedFrom(t, "1.1.0", 1)
			set(t, m.runs, false)
			m.answerOnceStarted(t)
		},
	} {
		t.Run(name, func(t *testing.T) {
			m := newMachine(t)
			before(t, m)
			db := os.Getenv("GASHO_DB")
			must(t, os.WriteFile(db, nil, 0o644))
			var code int
			var err error
			said := printed(t, func() { code, err = Install(nil, m.l) })
			if err != nil || code != 0 {
				t.Fatal(code, err)
			}
			if len(m.starts()) != 1 || !m.serviceRuns() {
				t.Fatalf("started %d times; it said:\n%s", len(m.starts()), said)
			}
			if _, onTrial := selfupdate.ReadTrial(m.l.TrialFile); onTrial {
				t.Error("it is on trial")
			}
			text, err := ServiceText(install.Managed(version.Version), m.l)
			must(t, err)
			if got := m.stands(t); got != [2]string{"versions/" + version.Version, text} {
				t.Errorf("installed: %q", got)
			}
			if _, err := os.Stat(selfupdate.DBCopyBefore(db, version.Version)); err != nil {
				t.Error("the database is not kept as it was")
			}
		})
	}
}

func TestServiceUseRefusesAVersionThatServesTheScreenItself(t *testing.T) {
	m := newMachine(t)
	m.installed(t)
	release(t, install.VersionDir(m.l, "1.1.0"), "1.1.0")
	was := m.stands(t)
	if err := ServiceUse([]string{"1.1.0"}, m.l); err == nil || !strings.Contains(err.Error(), "1.2.0 より前") {
		t.Fatal(err)
	}
	if got := m.stands(t); got != was || len(m.changes()) != 0 {
		t.Errorf("changed: %q %q", got, m.changes())
	}
}

func TestAnInstallThatFoundThePortInUseIsStartedByOneOnceThePortIsFree(t *testing.T) {
	m := newMachine(t)
	free := m.hold(t)
	for _, name := range []string{"the first", "again", "again, with another service's file"} {
		if strings.HasSuffix(name, "file") {
			must(t, os.WriteFile(m.service, []byte("old\n"), 0o644))
		}
		said := printed(t, func() {
			if code, err := Install(nil, m.l); err != nil || code != 0 {
				t.Fatal(name, code, err)
			}
		})
		if len(m.starts()) != 0 {
			t.Fatalf("%s: started on a port in use", name)
		}
		if !strings.Contains(said, fmt.Sprintf("port %d is in use", m.port)) || !strings.Contains(said, service.StartLater(m.service, service.UID())) {
			t.Errorf("%s: it said:\n%s", name, said)
		}
	}
	free()
	m.answerOnceStarted(t)
	if code, err := Install(nil, m.l); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if len(m.starts()) != 1 || !m.serviceRuns() {
		t.Errorf("started %d times once the port was free", len(m.starts()))
	}
}

// `launchctl disable`, `systemctl --user disable`.
func TestAnInstallStartsAServiceStoppedAndDisabled(t *testing.T) {
	m := newMachine(t)
	m.installed(t)
	set(t, m.runs, false)
	set(t, m.disabled, true)
	m.answerOnceStarted(t)
	if code, err := Install(nil, m.l); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if !m.serviceRuns() {
		t.Errorf("not started: %q", m.changes())
	}
}

func TestServiceInstallRestartsTheServiceThatRunsAndStartsNoneOnAPortInUse(t *testing.T) {
	m := newMachine(t)
	text := m.installed(t)
	first, _, _ := strings.Cut(text, "\n")
	m.hold(t)
	for _, runs := range []bool{false, true} {
		var want []string
		if runs {
			want = []string{first}
		}
		set(t, m.runs, runs)
		must(t, os.WriteFile(m.service, []byte("old\n"), 0o644))
		said := printed(t, func() { must(t, ServiceInstall(install.Managed(version.Version), m.l)) })
		if with := m.starts(); !slices.Equal(with, want) {
			t.Errorf("it runs: %v; started with %q", runs, with)
		}
		if strings.Contains(said, "is in use") == runs {
			t.Errorf("it runs: %v; it said:\n%s", runs, said)
		}
		if got := m.stands(t)[1]; got != text {
			t.Errorf("it runs: %v; the service's file is %q", runs, got)
		}
	}
}
