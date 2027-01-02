// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

// src/install.rs's tests of the Rust gasho-hub.
package install

import (
	"os"
	"os/exec"
	"path/filepath"
	"reflect"
	"runtime"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
)

func TestTheLayoutIsTheTypeScriptOnesAndAReleaseLiesFlatInItsFolder(t *testing.T) {
	l := LayoutIn("/h/.local/share/gasho/hub")
	for got, want := range map[string]string{
		l.Current:                        "/h/.local/share/gasho/hub/current",
		l.Launcher:                       "/h/.local/share/gasho/hub/launcher.mjs",
		l.TrialFile:                      "/h/.local/share/gasho/hub/trial.json",
		l.UpdateFile:                     "/h/.local/share/gasho/hub/update.json",
		l.RollbackFile:                   "/h/.local/share/gasho/hub/rollback.json",
		l.LastErrorFile:                  "/h/.local/share/gasho/hub/last-error.json",
		CLIIn(VersionDir(l, "0.28.1")):   "/h/.local/share/gasho/hub/versions/0.28.1/node_modules/@4rtofl/gasho-hub/lib/cli.js",
		BinaryIn(VersionDir(l, "1.0.0")): "/h/.local/share/gasho/hub/versions/1.0.0/gasho-hub",
	} {
		if got != want {
			t.Errorf("%s, want %s", got, want)
		}
	}
}

func TestThisMachineIsNamedAsNodeNamesIt(t *testing.T) {
	m := Machine()
	switch runtime.GOOS + "/" + runtime.GOARCH {
	case "linux/amd64":
		if m != "linux-x64" {
			t.Error(m)
		}
	case "darwin/arm64":
		if m != "darwin-arm64" {
			t.Error(m)
		}
	}
	if m == "" {
		t.Error("no name")
	}
}

func TestHowItWasInstalledFromWhereItRuns(t *testing.T) {
	l := LayoutIn("/h/d")
	dirs := []string{l.Versions, "/real/d/versions"}
	if got := InstallOf(BinaryIn(VersionDir(l, "1.0.0")), dirs); got != Managed("1.0.0") {
		t.Error(got)
	}
	if got := InstallOf("/real/d/versions/1.0.1/gasho-hub", dirs); got != Managed("1.0.1") {
		t.Error(got)
	}
	for _, other := range []string{
		filepath.Join(VersionDir(l, "1.0.0"), "web/gasho-hub"),
		filepath.Join(l.Versions, ".1.0.0-12-abc/gasho-hub"),
		"/tmp/gasho-hub.XXXX/gasho-hub",
		"/src/Gasho.Hub/go/bin/gasho-hub",
	} {
		if InstallOf(other, dirs).Managed {
			t.Error(other)
		}
	}
}

func TestTheScriptRunsCurrentsGashoHubElseTheTypeScriptLauncher(t *testing.T) {
	dir := t.TempDir()
	root := filepath.Join(dir, "hub")
	l := LayoutIn(root)
	if err := os.MkdirAll(VersionDir(l, "1.0.0"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.Symlink("versions/1.0.0", l.Current); err != nil {
		t.Fatal(err)
	}
	node := filepath.Join(dir, "node")
	if err := os.WriteFile(node, []byte("#!/bin/sh\necho node \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n"), 0o755); err != nil {
		t.Fatal(err)
	}
	run := func() string {
		argv := append(ManagedArgv(node, l), "start")
		out, err := exec.Command(argv[0], argv[1:]...).Output()
		if err != nil {
			t.Fatal(err)
		}
		return string(out)
	}
	if got, want := run(), "node --disable-warning=ExperimentalWarning "+root+"/launcher.mjs start "+root+" 1\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	binary := BinaryIn(VersionDir(l, "1.0.0"))
	if err := os.WriteFile(binary, []byte("#!/bin/sh\necho binary \"$@\" \"$GASHO_HUB_HOME\" \"$GASHO_HUB_LAUNCHER\"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	// Not runnable: still the launcher.
	if got := run(); !strings.HasPrefix(got, "node ") {
		t.Error(got)
	}
	if err := os.Chmod(binary, 0o755); err != nil {
		t.Fatal(err)
	}
	if got, want := run(), "binary start "+root+" 1\n"; got != want {
		t.Errorf("%q, want %q", got, want)
	}
	if got := ServiceArgv(Repo("/src/go/bin/gasho-hub"), "node", l); !reflect.DeepEqual(got, []string{"/src/go/bin/gasho-hub"}) {
		t.Error(got)
	}
}

func TestReleasesComeFromGasho4rtoflOrgUnlessToldOtherwise(t *testing.T) {
	if _, set := os.LookupEnv(latest.HubReleasesEnv); set {
		t.Skip(latest.HubReleasesEnv + " is set")
	}
	if got := ReleasesBase(); got != "https://gasho.4rtofl.org/hub" {
		t.Error(got)
	}
	if got := InstallCommand(); got != "curl -fsSL https://gasho.4rtofl.org/hub/install.sh | sh" {
		t.Error(got)
	}
	t.Setenv(latest.HubReleasesEnv, "http://127.0.0.1:1/hub//")
	if got := ReleasesBase(); got != "http://127.0.0.1:1/hub" {
		t.Error(got)
	}
}
