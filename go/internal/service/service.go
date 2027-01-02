// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package service keeps the Gasho server running: a systemd user service on Linux
// (~/.config/systemd/user/gasho-hub.service), a launchd agent on macOS (~/Library/LaunchAgents/local.gasho.hub.plist),
// the same files as the TypeScript gasho-hub's (service.ts of 4rtofl/Gasho.Legacy 3cbef57) and the Rust one's
// (src/service.rs). They run install.ServiceScript, which starts the version `current` links to; systemd starts it
// again when it ends with a failure (an update ends with 75), without giving up. Settings go in hub.env, never in the
// service's file.
//
// On Windows the sign-in starts a program that keeps it running (package keeper, signin.go): a value of the user's
// registry (HKCU\…\Run) names it and the service's file, service.json in gasho-hub's folder.
package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"os/user"
	"path/filepath"
	"runtime"
	"strconv"
	"strings"
	"syscall"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/port"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	SystemdUnit  = "gasho-hub.service"
	LaunchdLabel = "local.gasho.hub"
	// LaunchdGonePolls is how long launchd's agent may take to go after `launchctl bootout`, in steps of 0.2 s (10 s).
	LaunchdGonePolls = 50
	// LaunchdBootstrapRetries is how many quiet tries of `launchctl bootstrap`, a second apart, come before its last one
	// (whose error is shown).
	LaunchdBootstrapRetries = 5
)

// goos is the system the files are written for (a variable for the tests of both).
var goos = runtime.GOOS

// Input is what a service's file says.
type Input struct {
	// Argv is what runs the Gasho server, before "start".
	Argv []string
	// Cwd is the folder it runs in.
	Cwd string
	// Path is PATH for the Gasho server: gh (the plugin catalog) and node (a TypeScript version to go back to) are found
	// in it.
	Path string
	Home string
}

// addedByNpm says whether dir is a folder npm puts first on PATH while it runs a command (npx, npm exec, npm run):
// they mean nothing to a service.
func addedByNpm(dir string) bool {
	d := strings.TrimRight(dir, "/")
	return strings.HasSuffix(d, "node_modules/.bin") || strings.Contains(dir, "/_npx/") || strings.HasSuffix(d, "/node-gyp-bin")
}

// Path is the PATH the service gets: Node.js's folder first (when there is one), then this shell's PATH.
func Path(node, envPath string) string {
	nodeDir := ""
	if i := strings.LastIndex(node, "/"); i >= 0 {
		nodeDir = node[:i]
		if nodeDir == "" {
			nodeDir = "/"
		}
	}
	var out []string
	for _, d := range append([]string{nodeDir}, strings.Split(envPath, ":")...) {
		if d == "" || addedByNpm(d) || contains(out, d) {
			continue
		}
		out = append(out, d)
	}
	return strings.Join(out, ":")
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

// systemdQuote is a word of ExecStart: quoted, with \, " and % escaped, and $ written $$ (systemd expands $NAME
// there).
func systemdQuote(s string) string {
	r := strings.NewReplacer(`\`, `\\`, `"`, `\"`, "%", "%%", "$", "$$")
	return `"` + r.Replace(s) + `"`
}

// SystemdUnitText is the systemd user service. StartLimitIntervalSec=0: systemd never gives up starting it; a known good
// version that cannot bind its port yet keeps being tried instead of leaving Gasho down.
func SystemdUnitText(o Input) string {
	exec := make([]string, len(o.Argv))
	for i, a := range o.Argv {
		exec[i] = systemdQuote(a)
	}
	return fmt.Sprintf(`[Unit]
Description=Gasho サーバー（gasho-hub）
After=network-online.target
Wants=network-online.target
StartLimitIntervalSec=0

[Service]
Type=simple
WorkingDirectory=%s
ExecStart=%s start
Environment=%s
# GASHO_HUB_PORT などは、ここではなく ~/.config/gasho/hub.env に書く（Gasho サーバーが起動するときに読む）
Restart=on-failure
RestartSec=2

[Install]
WantedBy=default.target
`, strings.ReplaceAll(o.Cwd, "%", "%%"), strings.Join(exec, " "), systemdQuote("PATH="+o.Path))
}

func xml(s string) string {
	return strings.NewReplacer("&", "&amp;", "<", "&lt;", ">", "&gt;", `"`, "&quot;").Replace(s)
}

func unxml(s string) string {
	s = strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'").Replace(s)
	return strings.ReplaceAll(s, "&amp;", "&")
}

// LaunchdPlist is the launchd agent: KeepAlive starts it again whenever it ends.
func LaunchdPlist(o Input) string {
	log := xml(filepath.Join(o.Home, "Library/Logs/gasho-hub.log"))
	args := make([]string, 0, len(o.Argv)+1)
	for _, a := range append(append([]string{}, o.Argv...), "start") {
		args = append(args, "    <string>"+xml(a)+"</string>")
	}
	return fmt.Sprintf(`<?xml version="1.0" encoding="UTF-8"?>
<!DOCTYPE plist PUBLIC "-//Apple//DTD PLIST 1.0//EN" "http://www.apple.com/DTDs/PropertyList-1.0.dtd">
<plist version="1.0">
<dict>
  <key>Label</key>
  <string>%s</string>
  <key>ProgramArguments</key>
  <array>
%s
  </array>
  <key>WorkingDirectory</key>
  <string>%s</string>
  <key>EnvironmentVariables</key>
  <dict>
    <key>PATH</key>
    <string>%s</string>
  </dict>
  <key>RunAtLoad</key>
  <true/>
  <key>KeepAlive</key>
  <true/>
  <key>ThrottleInterval</key>
  <integer>5</integer>
  <key>StandardOutPath</key>
  <string>%s</string>
  <key>StandardErrorPath</key>
  <string>%s</string>
</dict>
</plist>
`, LaunchdLabel, strings.Join(args, "\n"), xml(o.Cwd), xml(o.Path), log, log)
}

// Text is the service's file for this system; false on a system without systemd or launchd.
func Text(o Input) (string, bool) {
	switch goos {
	case "linux":
		return SystemdUnitText(o), true
	case "darwin":
		return LaunchdPlist(o), true
	case "windows":
		return keeperFile(o), true
	}
	return "", false
}

// File is where the service's file goes; false on a system without systemd or launchd.
func File(home string) (string, bool) {
	switch goos {
	case "linux":
		config := os.Getenv("XDG_CONFIG_HOME")
		if config == "" {
			config = filepath.Join(home, ".config")
		}
		return filepath.Join(config, "systemd", "user", SystemdUnit), true
	case "darwin":
		return filepath.Join(home, "Library", "LaunchAgents", LaunchdLabel+".plist"), true
	case "windows":
		return filepath.Join(install.LayoutOf().Root, keeper.ServiceFile), true
	}
	return "", false
}

// Argv is what a service's file runs: the words of ExecStart (systemd) or of ProgramArguments (launchd); false when
// it has neither. On Windows, those of its JSON.
func Argv(text string) ([]string, bool) {
	if goos == "windows" {
		return keeperArgv(text)
	}
	for _, l := range strings.Split(text, "\n") {
		line, ok := strings.CutPrefix(strings.TrimSuffix(l, "\r"), "ExecStart=")
		if !ok {
			continue
		}
		words := []string{}
		r := []rune(line)
		for i := 0; i < len(r); {
			if r[i] == ' ' {
				i++
				continue
			}
			var word strings.Builder
			if r[i] == '"' {
				i++
				for i < len(r) {
					c := r[i]
					i++
					if c == '\\' {
						if i < len(r) {
							word.WriteRune(r[i])
							i++
						}
						continue
					}
					if c == '"' {
						break
					}
					word.WriteRune(c)
				}
				words = append(words, strings.ReplaceAll(strings.ReplaceAll(word.String(), "%%", "%"), "$$", "$"))
				continue
			}
			for i < len(r) && r[i] != ' ' {
				word.WriteRune(r[i])
				i++
			}
			words = append(words, word.String())
		}
		return words, true
	}
	_, array, ok := strings.Cut(text, "<key>ProgramArguments</key>")
	if !ok {
		return nil, false
	}
	array, _, _ = strings.Cut(array, "</array>")
	parts := strings.Split(array, "<string>")
	words := []string{}
	for _, p := range parts[1:] {
		if s, _, ok := strings.Cut(p, "</string>"); ok {
			words = append(words, unxml(s))
		} else {
			words = append(words, unxml(p))
		}
	}
	return words, true
}

// RunsScript says whether the service's file runs install.ServiceScript on l: the form that starts either a Go (or
// Rust) or a TypeScript version. The TypeScript gasho-hub's own file (`node launcher.mjs start`) cannot start a Go
// version. On Windows, which has neither of those before, whether it runs the gasho-hub of `current`.
func RunsScript(text string, l install.Layout) bool {
	argv, ok := Argv(text)
	if goos == "windows" {
		return ok && len(argv) == 2 && argv[0] == install.BinaryIn(l.Current) && argv[1] == "start"
	}
	return ok && len(argv) >= 6 && argv[0] == "/bin/sh" && argv[1] == "-c" && argv[2] == install.ServiceScript && argv[5] == l.Root
}

// Step is a command run to (re)load the service; one that MayFail is run quietly and its failure ignored. On Windows,
// which has no such commands, it is done here (Do), and What says it.
type Step struct {
	Argv    []string
	MayFail bool
	What    string
	Do      func() error
}

// LaunchdReplaceCommands are launchd's commands that replace a loaded agent with the one in file: bootout (it may
// fail: the agent was not loaded yet), then wait until launchd has let the agent go, then bootstrap, tried again a
// second later when it fails anyway, quietly but for the last try (#87 of 4rtofl/Gasho.Legacy). Before that it is
// enabled, as systemd's is: launchd refuses to bootstrap an agent disabled.
func LaunchdReplaceCommands(label, file string, uid int) []Step {
	domain := fmt.Sprintf("gui/%d", uid)
	target := domain + "/" + label
	wait := fmt.Sprintf(`i=0; while launchctl print "$1" >/dev/null 2>&1; do i=$((i+1)); [ "$i" -ge %d ] && exit 0; sleep 0.2; done`, LaunchdGonePolls)
	bootstrap := fmt.Sprintf(`n=0; until launchctl bootstrap "$1" "$2" 2>/dev/null; do n=$((n+1)); sleep 1; if [ "$n" -ge %d ]; then exec launchctl bootstrap "$1" "$2"; fi; done`, LaunchdBootstrapRetries)
	return []Step{
		{Argv: []string{"launchctl", "bootout", target}, MayFail: true},
		{Argv: []string{"/bin/sh", "-c", wait, "sh", target}, MayFail: true},
		{Argv: []string{"launchctl", "enable", target}, MayFail: true},
		{Argv: []string{"/bin/sh", "-c", bootstrap, "sh", domain, file}},
	}
}

func unitName() string { return strings.TrimSuffix(SystemdUnit, ".service") }

// ActivateCommands are the commands that make the service manager read the service's file again, enable it, and
// (with start) start the Gasho server with it, stopping the one it runs now. Without start, launchd's bootstrap is
// left for later: it starts the agent at once.
func ActivateCommands(file string, uid int, start bool) []Step {
	if goos == "darwin" {
		if start {
			return LaunchdReplaceCommands(LaunchdLabel, file, uid)
		}
		return nil
	}
	if goos == "windows" {
		return signInSteps(file, start)
	}
	steps := []Step{
		{Argv: []string{"systemctl", "--user", "daemon-reload"}},
		{Argv: []string{"systemctl", "--user", "enable", unitName()}},
	}
	if start {
		steps = append(steps, Step{Argv: []string{"systemctl", "--user", "restart", unitName()}})
	}
	return steps
}

// StartLater is the command that starts the service later, for a message.
func StartLater(file string, uid int) string {
	if goos == "darwin" {
		return fmt.Sprintf("launchctl bootstrap gui/%d %s", uid, file)
	}
	if goos == "windows" {
		return "gasho-hub service install"
	}
	return "systemctl --user start " + unitName()
}

// RestartSteps restart the running service (`service use`).
func RestartSteps(uid int) []Step {
	switch goos {
	case "darwin":
		return []Step{{Argv: []string{"launchctl", "kickstart", "-k", fmt.Sprintf("gui/%d/%s", uid, LaunchdLabel)}}}
	case "windows":
		file, _ := File(install.HomeDir())
		return []Step{startStep(file)}
	}
	return []Step{{Argv: []string{"systemctl", "--user", "restart", unitName()}}}
}

// Active says whether the service runs now. On macOS, whether launchd has the agent: KeepAlive has it run then.
func Active() bool {
	if goos == "darwin" {
		return exec.Command("launchctl", "print", fmt.Sprintf("gui/%d/%s", UID(), LaunchdLabel)).Run() == nil
	}
	if goos == "windows" {
		return keeper.Running(install.LayoutOf().Root)
	}
	return exec.Command("systemctl", "--user", "is-active", "--quiet", unitName()).Run() == nil
}

// UID is this user's id.
func UID() int { return os.Getuid() }

// RunSteps runs the steps; the first that fails (and may not) ends them with why.
func RunSteps(steps []Step) error {
	for _, s := range steps {
		if s.Do != nil {
			if err := s.Do(); err != nil && !s.MayFail {
				return fmt.Errorf("%s failed: %v", s.What, err)
			}
			continue
		}
		c := exec.Command(s.Argv[0], s.Argv[1:]...)
		if !s.MayFail {
			c.Stdout, c.Stderr = os.Stdout, os.Stderr
		}
		err := c.Run()
		if err != nil && !s.MayFail {
			return fmt.Errorf("%s failed: %s", strings.Join(s.Argv, " "), why(err))
		}
	}
	return nil
}

// why is how a command ended, as Rust's ExitStatus says it ("exit status: 1").
func why(err error) string {
	if exit, ok := errors.AsType[*exec.ExitError](err); ok {
		if status, ok := exit.Sys().(syscall.WaitStatus); ok && status.Signaled() {
			return "signal: " + strconv.Itoa(int(status.Signal()))
		}
		return "exit status: " + strconv.Itoa(exit.ExitCode())
	}
	return err.Error()
}

// RunAsService says whether the Gasho server runs as a service that starts it again when it ends: started by the
// service's script (which marks the environment, as the TypeScript launcher does) under systemd (INVOCATION_ID) or
// launchd (XPC_SERVICE_NAME), as the TypeScript gasho-hub's runAsService.
func RunAsService() bool { return RunAsServiceIn(os.LookupEnv) }

// RunAsServiceIn is RunAsService with the environment given.
func RunAsServiceIn(env func(string) (string, bool)) bool {
	if v, _ := env(install.LauncherEnv); v != "1" {
		return false
	}
	set := func(k string) bool { v, ok := env(k); return ok && v != "" }
	switch goos {
	case "linux":
		return set("INVOCATION_ID")
	case "darwin":
		return set("XPC_SERVICE_NAME")
	case "windows":
		return set(keeper.ServiceEnv)
	}
	return false
}

// LogHint is where the service's log is, for a message.
func LogHint(home string) string {
	if goos == "darwin" {
		return "tail -n 100 " + filepath.Join(home, "Library/Logs/gasho-hub.log")
	}
	if goos == "windows" {
		return `Get-Content -Tail 100 "` + filepath.Join(install.LayoutOf().Root, keeper.LogFile) + `"`
	}
	return "journalctl --user -u gasho-hub -n 100"
}

// Which is the first name on PATH that may be run; "" when there is none.
func Which(name string) string {
	for _, d := range filepath.SplitList(os.Getenv("PATH")) {
		if d == "" {
			continue
		}
		if f := filepath.Join(d, name); install.Executable(f) {
			return f
		}
	}
	return ""
}

// CellarNode is Homebrew's folder for one version of Node.js (<prefix>/Cellar/node[@x]/<version>/bin/node): its
// prefix and formula; ok is false for any other node.
func CellarNode(node string) (prefix, formula string, ok bool) {
	rest, ok := strings.CutSuffix(node, "/bin/node")
	if !ok {
		return "", "", false
	}
	i := strings.LastIndex(rest, "/Cellar/")
	if i < 0 {
		return "", "", false
	}
	prefix, after := rest[:i], rest[i+len("/Cellar/"):]
	formula, version, ok := strings.Cut(after, "/")
	if !ok || version == "" || strings.Contains(version, "/") || !(formula == "node" || strings.HasPrefix(formula, "node@")) {
		return "", "", false
	}
	if prefix == "" {
		prefix = "/"
	}
	return prefix, formula, true
}

// StableNode is not Homebrew's folder for this version of Node.js, which an upgrade removes: a link Homebrew keeps
// across its versions that leads to the same Node.js (node-path.ts of the TypeScript gasho-hub).
func StableNode(node string, realpath func(string) (string, bool)) string {
	prefix, formula, ok := CellarNode(node)
	if !ok {
		return node
	}
	target, ok := realpath(node)
	if !ok {
		return node
	}
	base := prefix
	if prefix == "/" {
		base = ""
	}
	for _, link := range []string{base + "/opt/" + formula + "/bin/node", base + "/bin/node"} {
		if r, ok := realpath(link); ok && r == target {
			return link
		}
	}
	return node
}

func realpath(f string) (string, bool) {
	r, err := sys.RealPath(f)
	if err != nil {
		return "", false
	}
	if abs, err := filepath.Abs(r); err == nil {
		r = abs
	}
	return r, true
}

// Node is the Node.js the service runs a TypeScript version with (when `current` goes back to one): the first node on
// PATH, as a path Homebrew keeps; "node" when there is none.
func Node() string {
	node := Which("node" + sys.Exe)
	if node == "" {
		return "node"
	}
	resolved, ok := realpath(node)
	if !ok {
		resolved = node
	}
	return StableNode(resolved, realpath)
}

// UserName is the name of the user running this (os.userInfo().username).
func UserName() string {
	if u, err := user.Current(); err == nil && u.Username != "" {
		return u.Username
	}
	return os.Getenv("USER")
}

// LingerHint says how to keep a user service running while its user is logged out (Linux, when lingering is off).
func LingerHint() {
	if goos != "linux" {
		return
	}
	u := UserName()
	out, err := exec.Command("loginctl", "show-user", u, "-p", "Linger", "--value").Output()
	if err == nil && strings.TrimSpace(string(out)) == "no" {
		fmt.Printf("to keep it running while you are logged out: loginctl enable-linger %s\n", u)
	}
}

// WriteFile writes the service's file, keeping a different one before it as <file>.bak. It says whether it changed.
func WriteFile(file, text string) (bool, error) {
	old, err := os.ReadFile(file)
	hadOld := err == nil
	if hadOld && string(old) == text {
		return false, nil
	}
	dir := filepath.Dir(file)
	if err := sys.MkdirAll(dir); err != nil {
		return false, fmt.Errorf("%s: %v", dir, errText(err))
	}
	// What it says is run: nobody else may write it, in a folder that others use too.
	files := []string{file}
	if hadOld {
		files = append(files, file+".bak")
	}
	if err := sys.OwnFiles(files...); err != nil {
		return false, fmt.Errorf("%s: %v", file, errText(err))
	}
	if hadOld {
		if err := os.WriteFile(file+".bak", old, 0o644); err != nil {
			return false, fmt.Errorf("%s.bak: %v", file, errText(err))
		}
		fmt.Printf("kept the old file as %s.bak\n", file)
	}
	if err := os.WriteFile(file, []byte(text), 0o644); err != nil {
		return false, fmt.Errorf("%s: %v", file, errText(err))
	}
	fmt.Printf("wrote %s\n", file)
	return true, nil
}

// errText is an error of the file system without the path it repeats.
func errText(err error) string {
	if pe, ok := errors.AsType[*os.PathError](err); ok {
		return pe.Err.Error()
	}
	return err.Error()
}

// PortInUse says whether another program has host:port already (another Gasho server, or gasho-web): it answers there,
// or the port cannot be listened on (package port).
func PortInUse(host string, p int) bool { return port.InUse(host, p) }
