// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package service

import (
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// What starts gasho-hub at the sign-in of Windows (4rtofl/Gasho.Epic#1565), checked on any system, through goos.

// on has the files and the commands be those of system.
func on(t *testing.T, system string) {
	was := goos
	goos = system
	t.Cleanup(func() { goos = was })
}

// Gasho.Hub#469 1: the sign-in starts gasho-hub-service beside the gasho-hub that `current` leads to, with the file
// that says what to run.
func TestTheSignInStartsWhatKeepsGashoHubRunning(t *testing.T) {
	on(t, "windows")
	root := filepath.Join(t.TempDir(), "利用者 の", "hub")
	t.Setenv("GASHO_HUB_HOME", root)
	l := install.LayoutOf()
	file, ok := File("/home/u")
	if want := filepath.Join(root, "service.json"); !ok || file != want {
		t.Errorf("%q, want %q", file, want)
	}
	argv := []string{install.BinaryIn(l.Current)}
	text, ok := Text(Input{Argv: argv, Cwd: "/home/u"})
	if !ok || !strings.HasSuffix(text, "}\n") {
		t.Fatalf("%v %q", ok, text)
	}
	if got, ok := Argv(text); !ok || !reflect.DeepEqual(got, []string{argv[0], "start"}) {
		t.Errorf("%q", got)
	}
	if !RunsScript(text, l) || RunsScript(text, install.LayoutIn("/elsewhere")) || RunsScript("{}", l) || RunsScript("", l) {
		t.Error("RunsScript does not tell what starts the version `current` leads to")
	}
	keeper := filepath.Join(l.Current, install.Keeper)
	if got, err := SignInCommand(file, text); err != nil || got != `"`+keeper+`" "`+file+`"` {
		t.Errorf("%s, %v", got, err)
	}
	if got, err := SignInCommand(file, "{}"); err == nil {
		t.Errorf("a file that runs nothing: %s", got)
	}
}

func TestTheStepsOnWindowsRegisterTheStartAndStartIt(t *testing.T) {
	on(t, "windows")
	names := func(steps []Step) (out []string) {
		for _, s := range steps {
			if s.Do == nil || s.Argv != nil {
				t.Errorf("%+v runs a command", s)
			}
			out = append(out, s.What)
		}
		return out
	}
	if got := names(ActivateCommands("/f", 501, true)); !reflect.DeepEqual(got, []string{"registering the start at the sign-in", "starting gasho-hub"}) {
		t.Errorf("%q", got)
	}
	if got := names(ActivateCommands("/f", 501, false)); !reflect.DeepEqual(got, []string{"registering the start at the sign-in"}) {
		t.Errorf("%q", got)
	}
	if got := names(RestartSteps(501)); !reflect.DeepEqual(got, []string{"starting gasho-hub"}) {
		t.Errorf("%q", got)
	}
	if got := StartLater("/f", 501); got != "gasho-hub service install" {
		t.Error(got)
	}
	t.Setenv("GASHO_HUB_HOME", "/h")
	if got := LogHint("/home/u"); got != `Get-Content -Tail 100 "`+filepath.Join("/h", "gasho-hub.log")+`"` {
		t.Error(got)
	}
}

func TestOnWindowsItRunsAsTheServiceWhenTheKeeperStartedIt(t *testing.T) {
	on(t, "windows")
	for _, c := range []struct {
		env  map[string]string
		want bool
	}{
		{map[string]string{"GASHO_HUB_LAUNCHER": "1", "GASHO_HUB_SERVICE": "12"}, true},
		{map[string]string{"GASHO_HUB_LAUNCHER": "1"}, false},
		{map[string]string{"GASHO_HUB_SERVICE": "12"}, false},
	} {
		if got := RunAsServiceIn(func(k string) (string, bool) { v, ok := c.env[k]; return v, ok }); got != c.want {
			t.Errorf("%v: %v", c.env, got)
		}
	}
}
