// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// src/installer.rs's tests of the Rust gasho-hub.
package installer

import (
	"os"
	"path/filepath"
	"reflect"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/channel"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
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

func TestGashoHubChannelIsBetaStableOrNothing(t *testing.T) {
	for value, want := range map[string]channel.Channel{"": "", "beta": channel.Beta, "stable": channel.Stable} {
		if got, err := ChannelOf(value); got != want || err != nil {
			t.Errorf("%q: %q %v", value, got, err)
		}
	}
	if _, err := ChannelOf("Stable"); err == nil || err.Error() != "GASHO_HUB_CHANNEL is neither beta nor stable: Stable" {
		t.Errorf("%v", err)
	}
}
