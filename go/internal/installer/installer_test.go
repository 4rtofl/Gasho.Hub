// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// src/installer.rs's tests of the Rust gasho-hub.
package installer

import (
	"net"
	"os"
	"path/filepath"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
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
	must(t, os.MkdirAll(filepath.Join(dir, "web"), 0o755))
	must(t, os.WriteFile(filepath.Join(dir, "web/index.html"), []byte("<!doctype html>"), 0o644))
	must(t, os.WriteFile(filepath.Join(dir, "web/build.json"), []byte(`{"build":"x"}`), 0o644))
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
	if got := FoundIn(l, "1.0.0"); got != (Found{Other: "0.28.1"}) {
		t.Error(got)
	}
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

// serviceManager stands in for launchctl and systemctl: it writes down what it is told, with the first line of the
// service's file then, and cannot start the service while the file `broken` is there.
const serviceManager = `#!/bin/sh
line=
[ ! -e "$TEST_SERVICE" ] || read -r line <"$TEST_SERVICE"
echo "$* ($line)" >>"$TEST_TOLD"
case "$1 $2" in
  print*) exit 1 ;;
  bootstrap* | "--user restart") [ ! -e "$TEST_BROKEN" ] ;;
esac
`

// machine is a home for Install to run in, with this version's release in its folder already (Install keeps it).
type machine struct {
	l                     install.Layout
	service, told, broken string
	port                  int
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
	m := machine{l: install.LayoutIn(filepath.Join(tmp, "hub")), told: filepath.Join(tmp, "told"), broken: filepath.Join(tmp, "broken"), port: port}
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
	must(t, selfupdate.SwitchTo(m.l, version.Version))
	text, err := ServiceText(install.Managed(version.Version), m.l)
	must(t, err)
	must(t, os.WriteFile(m.service, []byte(text), 0o644))
	if code, err := Install(nil, m.l); err != nil || code != 0 {
		t.Fatal(code, err)
	}
	if told, err := os.ReadFile(m.told); err == nil {
		t.Errorf("the same file, and the service manager was told: %s", told)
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
