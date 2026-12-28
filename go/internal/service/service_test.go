// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// src/service.rs's tests of the Rust gasho-hub. The files and commands of both systems are checked on either, through
// goos.
package service

import (
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

func input(argv []string, cwd string) Input {
	return Input{Argv: argv, Cwd: cwd, Path: "/opt/node 24/bin:/usr/bin", Home: "/home/u"}
}

func on(t *testing.T, system string) {
	was := goos
	goos = system
	t.Cleanup(func() { goos = was })
}

func has(t *testing.T, text, part string) {
	t.Helper()
	if !strings.Contains(text, part) {
		t.Errorf("no %q in\n%s", part, text)
	}
}

func TestTheSystemdUnitQuotesItsCommandEscapesPercentAndDollarAndNeverGivesUp(t *testing.T) {
	argv := []string{"/opt/node 24/bin/node", `say "hi" \ back 100% $1`}
	unit := SystemdUnitText(input(argv, "/home/u/Gasho 100%"))
	has(t, unit, "\nWorkingDirectory=/home/u/Gasho 100%%\n")
	has(t, unit, `ExecStart="/opt/node 24/bin/node" "say \"hi\" \\ back 100%% $$1" start`)
	has(t, unit, "\nEnvironment=\"PATH=/opt/node 24/bin:/usr/bin\"\n")
	has(t, unit, "\nStartLimitIntervalSec=0\n")
	has(t, unit, "\nRestart=on-failure\n")
	// Read back as written.
	got, ok := Argv(unit)
	if want := append(append([]string{}, argv...), "start"); !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestTheLaunchdAgentRunsStartWithItsPathsEscapedAndLogsInLibraryLogs(t *testing.T) {
	mac := `/Users/u/Gasho & <co>'s "hub"`
	argv := []string{"/bin/sh", mac + "/x"}
	in := input(argv, mac)
	in.Home = "/Users/u"
	plist := LaunchdPlist(in)
	has(t, plist, "<string>local.gasho.hub</string>")
	has(t, plist, "<string>/Users/u/Gasho &amp; &lt;co&gt;'s &quot;hub&quot;/x</string>\n    <string>start</string>")
	has(t, plist, "<string>/Users/u/Library/Logs/gasho-hub.log</string>")
	has(t, plist, "<key>PATH</key>\n    <string>/opt/node 24/bin:/usr/bin</string>")
	got, ok := Argv(plist)
	if want := []string{"/bin/sh", mac + "/x", "start"}; !ok || !reflect.DeepEqual(got, want) {
		t.Errorf("%q, want %q", got, want)
	}
}

func TestTheFileRunsTheScriptOrNot(t *testing.T) {
	l := install.LayoutIn("/home/u/.local/share/gasho/hub")
	argv := install.ManagedArgv("/usr/bin/node", l)
	for _, text := range []string{SystemdUnitText(input(argv, "/home/u")), LaunchdPlist(input(argv, "/home/u"))} {
		if !RunsScript(text, l) {
			t.Errorf("does not run the script:\n%s", text)
		}
		if RunsScript(text, install.LayoutIn("/elsewhere")) {
			t.Errorf("runs the script of another layout:\n%s", text)
		}
	}
	// The TypeScript gasho-hub's own file.
	ts := []string{"/usr/bin/node", "--disable-warning=ExperimentalWarning", l.Launcher}
	if RunsScript(SystemdUnitText(input(ts, "/home/u")), l) {
		t.Error("the TypeScript gasho-hub's file runs the script")
	}
}

func TestTheServicesPathHasNodeFirstAndNotTheFoldersNpmAdds(t *testing.T) {
	shell := "/home/u/.npm/_npx/24d8/node_modules/.bin:/home/u/Gasho/node_modules/.bin:/opt/node/bin:/usr/bin:/usr/bin"
	for _, c := range [][3]string{
		{"/opt/node/bin/node", shell, "/opt/node/bin:/usr/bin"},
		{"/usr/bin/node", "", "/usr/bin"},
		{"node", "/usr/bin", "/usr/bin"},
	} {
		if got := Path(c[0], c[1]); got != c[2] {
			t.Errorf("%s %s: %s, want %s", c[0], c[1], got, c[2])
		}
	}
}

func words(steps []Step) []string {
	var out []string
	for _, s := range steps {
		out = append(out, strings.Join(s.Argv, " "))
	}
	return out
}

func TestTheCommandsThatLoadTheService(t *testing.T) {
	on(t, "linux")
	want := []string{
		"systemctl --user daemon-reload",
		"systemctl --user enable gasho-hub",
		"systemctl --user restart gasho-hub",
	}
	if got := words(ActivateCommands("/f", 501, true)); !reflect.DeepEqual(got, want) {
		t.Errorf("%q", got)
	}
	if got := ActivateCommands("/f", 501, false); len(got) != 2 {
		t.Errorf("%q", words(got))
	}
	mac := LaunchdReplaceCommands(LaunchdLabel, "/f", 501)
	if got := strings.Join(mac[0].Argv, " "); got != "launchctl bootout gui/501/local.gasho.hub" {
		t.Error(got)
	}
	// launchd starts no agent that is disabled; systemd's enable is above.
	if got := strings.Join(mac[2].Argv, " "); got != "launchctl enable gui/501/local.gasho.hub" {
		t.Error(got)
	}
	last := mac[len(mac)-1]
	if len(mac) != 4 || !mac[0].MayFail || !mac[1].MayFail || !mac[2].MayFail || last.MayFail {
		t.Errorf("%+v", mac)
	}
	if got := last.Argv[3:]; !reflect.DeepEqual(got, []string{"sh", "gui/501", "/f"}) {
		t.Error(got)
	}
	on(t, "darwin")
	if got := ActivateCommands("/f", 501, true); !reflect.DeepEqual(got, mac) {
		t.Errorf("%q", words(got))
	}
}

func TestItRunsAsTheServiceOnlyWhenTheScriptStartedItUnderSystemdOrLaunchd(t *testing.T) {
	env := func(pairs ...string) func(string) (string, bool) {
		return func(k string) (string, bool) {
			for i := 0; i < len(pairs); i += 2 {
				if pairs[i] == k {
					return pairs[i+1], true
				}
			}
			return "", false
		}
	}
	for _, system := range []string{"linux", "darwin"} {
		t.Run(system, func(t *testing.T) {
			on(t, system)
			for _, c := range []struct {
				env  func(string) (string, bool)
				want bool
			}{
				{env("GASHO_HUB_LAUNCHER", "1", "INVOCATION_ID", "x"), system == "linux"},
				{env("INVOCATION_ID", "x"), false},
				{env("GASHO_HUB_LAUNCHER", "1"), false},
				{env("GASHO_HUB_LAUNCHER", "1", "XPC_SERVICE_NAME", "local.gasho.hub"), system == "darwin"},
			} {
				if got := RunAsServiceIn(c.env); got != c.want {
					t.Errorf("%v, want %v", got, c.want)
				}
			}
		})
	}
}

func TestHomebrewsNodeIsNamedByALinkThatOutlivesItsVersion(t *testing.T) {
	prefix, formula, ok := CellarNode("/opt/homebrew/Cellar/node@24/24.1.0/bin/node")
	if got := fmt.Sprintln(prefix, formula, ok); got != "/opt/homebrew node@24 true\n" {
		t.Error(got)
	}
	if _, _, ok := CellarNode("/usr/bin/node"); ok {
		t.Error("/usr/bin/node is in no Cellar")
	}
	real := func(f string) (string, bool) {
		switch f {
		case "/opt/homebrew/Cellar/node/24.1.0/bin/node", "/opt/homebrew/bin/node":
			return "R", true
		}
		return "", false
	}
	if got := StableNode("/opt/homebrew/Cellar/node/24.1.0/bin/node", real); got != "/opt/homebrew/bin/node" {
		t.Error(got)
	}
	if got := StableNode("/usr/bin/node", real); got != "/usr/bin/node" {
		t.Error(got)
	}
}

func TestWhetherTheServiceRunsIsAskedOfTheServiceManager(t *testing.T) {
	defer func(g string) { goos = g }(goos)
	bin := t.TempDir()
	t.Setenv("PATH", bin)
	t.Setenv("TEST_ASKED", filepath.Join(bin, "asked"))
	for _, c := range [][3]string{
		{"linux", "systemctl", "--user is-active --quiet gasho-hub"},
		{"darwin", "launchctl", fmt.Sprintf("print gui/%d/local.gasho.hub", os.Getuid())},
	} {
		goos = c[0]
		for ends, want := range map[string]bool{"0": true, "3": false} {
			script := "#!/bin/sh\necho \"$*\" >\"$TEST_ASKED\"\nexit " + ends + "\n"
			if err := os.WriteFile(filepath.Join(bin, c[1]), []byte(script), 0o755); err != nil {
				t.Fatal(err)
			}
			if got := Active(); got != want {
				t.Errorf("%s ends with %s: %v", c[1], ends, got)
			}
			if asked, _ := os.ReadFile(filepath.Join(bin, "asked")); string(asked) != c[2]+"\n" {
				t.Errorf("%s was asked %q", c[1], asked)
			}
		}
	}
}
