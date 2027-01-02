// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// The command line of gasho-hub on Laravel Go (Gasho.Hub#13), as src/main.rs of the Rust gasho-hub (and cli.ts of
// the TypeScript one, 4rtofl/Gasho.Legacy 3cbef57) has it: `start` (the default) serves; `version` and `check-db` are
// what an update asks of a version before it switches to it; `pair`, `devices` and `revoke` register devices and take
// them off; `logs` prints its log; `plugin` adds, lists and removes the installed plugins. The commands that work on hub.db run in Laravel
// Go's console (App.Call), on an application made on that database; Laravel Go's own commands (serve, migrate, ...) are
// not gasho-hub's, and are not offered. `install` and `service` put a release in its folder and keep it running
// (package installer).
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"os/signal"
	"runtime"
	"syscall"

	"go.laravel.com/console"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/installer"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/selfupdate"
	"github.com/4rtofl/Gasho.Hub/go/internal/serve"
	"github.com/4rtofl/Gasho.Hub/go/internal/service"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
)

var usage = `usage:
  gasho-hub install          install this release in a folder of its own and keep it running (a systemd user
                             service on Linux, a launchd agent on macOS), taking over from the version installed;
                             install.sh runs it
  gasho-hub start            start the Gasho server
  gasho-hub pair [--kind browser|machine|senju]
                             issue a registration code (valid for 10 minutes, single use), with --kind for a device
                             of that kind only
  gasho-hub devices          list registered browsers and working servers
  gasho-hub revoke <id>      revoke a registration (the server disconnects it within 30 s)
  gasho-hub plugin add <folder>          install a plugin (a built dist/ folder), replacing one with its id
  gasho-hub plugin add --link <folder>   install it as a link, for a plugin being developed (hot reload)
  gasho-hub plugin list                  list the installed plugins
  gasho-hub plugin remove <id>           remove a plugin, and the settings the Gasho server keeps for it
  gasho-hub service install  write the file that keeps the installed version running again, and restart it
  gasho-hub service print    print the file that keeps the Gasho server running
  gasho-hub service use <version>   switch to another version, on trial as an update is
  gasho-hub check-db <file>  open (and migrate) a hub.db as this version would, and say ok
  gasho-hub logs [--since <time>] [--until <time>] [--level <level>] [--grep <text>] [--limit <lines>] [--json]
                             print the newest lines of the Gasho server's own log, also while it is stopped
  gasho-hub version          print the version
The running Gasho server picks up added, changed and removed plugins at once (GASHO_PLUGINS_DIR). The plugins of
GashoPlugins (GASHO_PLUGIN_REPO) are added from the plugins screen instead. Settings such as GASHO_HUB_PORT go in
hub.env (GASHO_HUB_ENV, or ~/.config/gasho/hub.env; NAME=value per line).`

// usageWindows is what Windows has besides.
const usageWindows = `
  gasho-hub uninstall        (Windows) stop gasho-hub and remove it; the registrations, the plugins and hub.env stay`

func init() {
	if installer.CanUninstall {
		usage += usageWindows
	}
}

func main() {
	// Where this program is, before an update points `current` elsewhere.
	install.ThisProgram()
	os.Exit(run(os.Args[1:]))
}

func run(args []string) int {
	// The Gasho server's own settings, read by every command; a value set in the shell wins (GASHO_HUB_ENV=off: not
	// read). Laravel Go's .env is never read (app.Options).
	config.LoadEnvFile()
	command := "start"
	if len(args) > 0 {
		command = args[0]
	}
	switch command {
	case "start":
		return start()
	case "install":
		code, err := installer.Install(args[1:], install.LayoutOf())
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return code
	case "uninstall":
		if !installer.CanUninstall || len(args) > 1 {
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		if err := installer.Uninstall(install.LayoutOf()); err != nil {
			fmt.Fprintln(os.Stderr, err)
			return 1
		}
		return 0
	case "service":
		return serviceCommand(args[1:])
	case "version":
		fmt.Println(version.Version)
		return 0
	case "logs":
		return logs(args[1:])
	case "pair":
		return call(config.DBFile(), append([]string{command}, args[1:]...)...)
	case "devices":
		return call(config.DBFile(), command)
	case "revoke":
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, usage)
			return 2
		}
		return call(config.DBFile(), "revoke", args[1])
	case "plugin":
		return plugin(args[1:])
	case "check-db":
		// An update checks that this version opens (and migrates) a copy of the database.
		if len(args) < 2 {
			fmt.Fprintln(os.Stderr, "usage: gasho-hub check-db <file>")
			return 2
		}
		return call(args[1], args...)
	default:
		fmt.Fprintln(os.Stderr, usage)
		return 2
	}
}

// serviceCommand is `service install|print|use`.
func serviceCommand(args []string) int {
	l := install.LayoutOf()
	how := install.ThisInstall(l)
	var err error
	sub := ""
	if len(args) > 0 {
		sub = args[0]
	}
	switch sub {
	case "install":
		err = installer.ServiceInstall(how, l)
	case "print":
		var text string
		if text, err = installer.ServicePrint(how, l); err == nil {
			fmt.Print(text)
		}
	case "use":
		err = installer.ServiceUse(args[1:], l)
	default:
		err = errors.New(usage)
	}
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	return 0
}

// start serves until SIGINT or SIGTERM; a second one ends the process at once. As the service, a version on trial
// first counts its start, or goes back to the version before (package selfupdate).
func start() int {
	asService := service.RunAsService()
	if _, kept := os.LookupEnv(keeper.ServiceEnv); kept {
		// Its keeper writes its standard error in a file. What gasho-hub starts is not started by it.
		hublog.KeepNoLocal()
		_ = os.Unsetenv(keeper.ServiceEnv)
	}
	// The log's files are written from here on, and by no other command: what those print is read by others (pair's).
	defer hublog.Begin()()
	defer hublog.Crash()
	l := install.LayoutOf()
	how := install.ThisInstall(l)
	kind := "not installed"
	if how.Managed {
		kind = "installed"
	}
	hublog.Start(fmt.Sprintf("gasho-hub %s started (pid %d, %s-%s, %s)", version.Version, os.Getpid(), runtime.GOOS, runtime.GOARCH, kind))
	if how.Managed && asService && selfupdate.StartOnTrial(l, version.Version, hublog.Warn, selfupdate.NowMs()) != "" {
		return selfupdate.UpdateExitCode
	}
	setup := selfupdate.Setup{Install: how, Layout: l, Service: asService}
	if how.Managed {
		if file, ok := service.File(install.HomeDir()); ok {
			setup.ServiceFile = file
		}
	}
	cfg, err := config.FromEnv()
	if err != nil {
		hublog.Errorf("%v", err)
		return 1
	}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	context.AfterFunc(ctx, stop)
	// Windows has no SIGTERM; what keeps gasho-hub running tells it to end (package keeper).
	if err := sys.OnTold(hublog.Crash, stop); err != nil {
		hublog.Warnf("it cannot be told to end: %v", err)
	}
	if err := serve.Start(ctx, cfg, setup); err != nil {
		hublog.Errorf("%v", err)
		return 1
	}
	return 0
}

// call runs a command of Laravel Go's console on an application made on the database dbFile.
func call(dbFile string, args ...string) int {
	application, err := app.New(dbFile)
	if err != nil {
		hublog.Log(err.Error())
		return 1
	}
	defer application.Close()
	err = application.Call(context.Background(), console.New(os.Stdin, os.Stdout, os.Stderr), args...)
	if err == nil {
		return 0
	}
	code := 1
	if exit, ok := errors.AsType[*console.ExitError](err); ok {
		code, err = exit.Code, exit.Err
	}
	if err != nil {
		hublog.Log(err.Error())
	}
	return code
}
