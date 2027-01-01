// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package install is how this gasho-hub was installed: built from a clone of the repository (go build), or by
// install.sh (`gasho-hub install`) in a folder of its own per version (Layout), which Gasho can update: src/install.rs
// of the Rust gasho-hub, modeled on gasho-daemon's. The folders, the files beside them and the service's command are
// shared with the TypeScript gasho-hub (npm's 0.y.z, install.ts and launcher.ts of 4rtofl/Gasho.Legacy 3cbef57) and the
// Rust one, so that each can run from what another set up: a folder of `versions` holds a release flat (gasho-hub and
// web/ side by side, as its tarball has them), or the npm package of the TypeScript one
// (node_modules/@4rtofl/gasho-hub).
package install

import (
	"os"
	"path/filepath"
	"runtime"
	"strings"
	"sync"

	"github.com/4rtofl/Gasho.Hub/go/internal/latest"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// TSPackage is the TypeScript gasho-hub's npm package (0.y.z), as a folder of `versions` holds it.
	TSPackage = "@4rtofl/gasho-hub"
	// Program is the program of a release (before 1.2.0, the screen in web/ was beside it).
	Program = "gasho-hub" + sys.Exe
	// PluginHost runs the hub parts of plugins (plugin API 2), beside Program in a release (4rtofl/Gasho.Hub#335):
	// built from Gasho.Daemon (its plugin-host/), as gasho-hub starts it.
	PluginHost = "gasho-plugin-host" + sys.Exe
	// Keeper keeps Program running on Windows (package keeper), beside it in a release for Windows.
	Keeper = "gasho-hub-service" + sys.Exe
	// LauncherEnv is how the service marks the process it starts (the TypeScript launcher's GASHO_HUB_LAUNCHER): with
	// INVOCATION_ID (systemd) or XPC_SERVICE_NAME (launchd), the Gasho server knows that it runs as the service.
	LauncherEnv = "GASHO_HUB_LAUNCHER"
	// ServiceScript is what the service set up by `gasho-hub install` runs: /bin/sh -c ServiceScript gasho-hub <node>
	// <root> start. It runs current's gasho-hub if it has one, else the TypeScript gasho-hub's launcher (beside
	// `current`, launcher.ts), so that a version that goes back by switching `current` starts as it is, whichever it
	// is. Either finds its layout in GASHO_HUB_HOME and knows it runs as the service by GASHO_HUB_LAUNCHER, as the
	// TypeScript launcher sets them. The values are arguments, never quoted into it. The same text as the Rust
	// gasho-hub's: a service's file written by either runs the other.
	ServiceScript = `n=$1 r=$2; shift 2; export GASHO_HUB_HOME="$r" GASHO_HUB_LAUNCHER=1; [ -x "$r/current/gasho-hub" ] && exec "$r/current/gasho-hub" "$@"; exec "$n" --disable-warning=ExperimentalWarning "$r/launcher.mjs" "$@"`
)

// Install is how this gasho-hub was installed: Managed with its Version when it is the gasho-hub of a folder of
// `versions` (installed by `gasho-hub install` or by an update), else from a clone (or run from anywhere else) with
// its Program.
type Install struct {
	Managed bool
	// Version is the folder of `versions` it runs from (Managed).
	Version string
	// Program is the program as it is (not Managed).
	Program string
}

// Repo is a gasho-hub built from a clone (or run from where install.sh unpacked it).
func Repo(program string) Install { return Install{Program: program} }

// Managed is a gasho-hub installed in versions/<version> of the layout.
func Managed(version string) Install { return Install{Managed: true, Version: version} }

// Layout is where `gasho-hub install` and updates put gasho-hub: each version in a folder of its own (versions/1.0.0/,
// flat), and `current`, a link to the one the service runs. Switching versions changes the link alone; the service's
// file stays as it is. The database, the plugins and the caches are not here (package config).
type Layout struct {
	Root     string
	Versions string
	// Current is the link to the version in use (versions/<version>).
	Current string
	// Launcher is the TypeScript gasho-hub's launcher (lib/launcher.js of its last version that started well): what
	// the service runs when `current` is a TypeScript version.
	Launcher string
	// UpdateFile is the last update that went through: { from, to, at }.
	UpdateFile string
	// TrialFile is an update on trial: { from, to, at, starts }.
	TrialFile string
	// RollbackFile is the last update that went back by itself: { from, to, error, at }.
	RollbackFile string
	// LastErrorFile is why the version on trial ended: { message, at }.
	LastErrorFile string
}

// LayoutOf is the layout under GASHO_HUB_HOME, else under $XDG_DATA_HOME/gasho/hub (~/.local/share/gasho/hub, or
// %LOCALAPPDATA%\gasho\hub on Windows), as the TypeScript gasho-hub's layoutOf.
func LayoutOf() Layout {
	root := os.Getenv("GASHO_HUB_HOME")
	if root == "" {
		root = DefaultRoot()
	}
	return LayoutIn(root)
}

// DefaultRoot is the folder of LayoutOf without GASHO_HUB_HOME: one that is gasho-hub's alone.
func DefaultRoot() string {
	data := os.Getenv("XDG_DATA_HOME")
	if data == "" {
		data = sys.DataDir(os.Getenv)
	}
	return filepath.Join(data, "gasho", "hub")
}

// LayoutIn is the layout under root.
func LayoutIn(root string) Layout {
	at := func(name string) string { return filepath.Join(root, name) }
	return Layout{
		Root:          root,
		Versions:      at("versions"),
		Current:       at("current"),
		Launcher:      at("launcher.mjs"),
		UpdateFile:    at("update.json"),
		TrialFile:     at("trial.json"),
		RollbackFile:  at("rollback.json"),
		LastErrorFile: at("last-error.json"),
	}
}

// HomeDir is this user's folder (HOME, or USERPROFILE on Windows).
func HomeDir() string { return sys.Home(os.Getenv) }

// IsVersion is a version as a release (and the npm registry) has it, and as a folder of `versions` is named: x.y.z.
func IsVersion(s string) bool { return latest.IsVersion(s) }

// VersionDir is the folder of version.
func VersionDir(l Layout, version string) string { return filepath.Join(l.Versions, version) }

// TSPackageIn is the TypeScript gasho-hub's package in a folder of `versions`.
func TSPackageIn(dir string) string {
	return filepath.Join(append([]string{dir, "node_modules"}, strings.Split(TSPackage, "/")...)...)
}

// CLIIn is the TypeScript gasho-hub's cli.js in a folder of `versions`.
func CLIIn(dir string) string { return filepath.Join(TSPackageIn(dir), "lib", "cli.js") }

// BinaryIn is gasho-hub in a folder of `versions` (or wherever a release is unpacked).
func BinaryIn(dir string) string { return filepath.Join(dir, Program) }

// PluginHostIn is gasho-plugin-host in the folder of a release.
func PluginHostIn(dir string) string { return filepath.Join(dir, PluginHost) }

// Executable says whether a file may be run (fs.accessSync(file, X_OK)).
func Executable(file string) bool { return sys.Executable(file) }

// IsFile says whether path is a file (through links).
func IsFile(path string) bool {
	st, err := os.Stat(path)
	return err == nil && st.Mode().IsRegular()
}

// ProgramIn is what runs the version installed in dir: its gasho-hub if it may be run (as ServiceScript chooses, with
// [ -x ]), else the TypeScript one's cli.js on Node.js; nil when it has neither (not a whole install).
func ProgramIn(dir, node string) []string {
	if binary := BinaryIn(dir); Executable(binary) {
		return []string{binary}
	}
	if cli := CLIIn(dir); IsFile(cli) {
		return []string{node, cli}
	}
	return nil
}

// Machine is this machine as Node.js names it (process.platform-process.arch), as a release names its tarballs.
func Machine() string {
	arch := runtime.GOARCH
	switch arch {
	case "amd64":
		arch = "x64"
	case "386":
		arch = "ia32"
	}
	return runtime.GOOS + "-" + arch
}

// VersionsDirs is the layout's versions folder, as configured and as its real path (they differ when a folder above
// it is a link).
func VersionsDirs(l Layout) []string {
	dirs := []string{l.Versions}
	if real, err := sys.RealPath(l.Versions); err == nil && real != l.Versions {
		dirs = append(dirs, real)
	}
	return dirs
}

// InstallOf is how the program at program (its real path) was installed: as the gasho-hub of a folder of
// versionsDirs, or else built from a clone (or run from anywhere else, such as where install.sh unpacked it).
func InstallOf(program string, versionsDirs []string) Install {
	for _, dir := range versionsDirs {
		rel, err := filepath.Rel(dir, program)
		if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
			continue
		}
		version, _, _ := strings.Cut(rel, string(filepath.Separator))
		if IsVersion(version) && BinaryIn(filepath.Join(dir, version)) == program {
			return Managed(version)
		}
	}
	return Repo(program)
}

// ThisProgram is this program's real path (through ~/.local/bin/gasho-hub and `current`), as it was when first asked:
// Windows says the path it was started by, and `current` may lead elsewhere since (main asks first).
var ThisProgram = sync.OnceValue(func() string {
	exe, err := os.Executable()
	if err != nil {
		return ""
	}
	if real, err := sys.RealPath(exe); err == nil {
		return real
	}
	return exe
})

// ThisInstall is how this program was installed.
func ThisInstall(l Layout) Install { return InstallOf(ThisProgram(), VersionsDirs(l)) }

// ReleasesBase is where releases are downloaded from: GASHO_HUB_RELEASES, else gasho.4rtofl.org/hub (the same as
// package latest reads).
func ReleasesBase() string {
	if b := os.Getenv(latest.HubReleasesEnv); b != "" {
		return strings.TrimRight(b, "/")
	}
	return latest.DefaultHubReleases
}

// InstallCommand is what runs on the Gasho server's machine to install gasho-hub, to switch from the TypeScript one,
// or to set it up again. On Windows (in PowerShell) it is the .exe of the latest release on GitHub.
func InstallCommand() string {
	if runtime.GOOS == "windows" {
		return `curl.exe -fsSLo "$env:TEMP\gasho-hub-setup.exe" ` + WindowsSetupURL + `; & "$env:TEMP\gasho-hub-setup.exe"`
	}
	return "curl -fsSL " + ReleasesBase() + "/install.sh | sh"
}

// WindowsSetupURL is the .exe that installs the latest release on Windows (cmd/gasho-hub-setup).
const WindowsSetupURL = "https://github.com/4rtofl/Gasho.Hub/releases/latest/download/gasho-hub-windows-x64.exe"

// ManagedArgv is what the service set up by `gasho-hub install` runs (before "start"), with node for a version without
// gasho-hub (the TypeScript one).
func ManagedArgv(node string, l Layout) []string {
	return []string{"/bin/sh", "-c", ServiceScript, Program, node, l.Root}
}

// ServiceArgv is what the service runs (before "start"): the version that `current` links to (ServiceScript; on
// Windows, which has no TypeScript version to go back to, its program), or the program built from a clone.
func ServiceArgv(i Install, node string, l Layout) []string {
	if !i.Managed {
		return []string{i.Program}
	}
	if runtime.GOOS == "windows" {
		return []string{BinaryIn(l.Current)}
	}
	return ManagedArgv(node, l)
}
