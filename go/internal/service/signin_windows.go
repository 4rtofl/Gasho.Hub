// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package service

import (
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"time"

	"golang.org/x/sys/windows"
	"golang.org/x/sys/windows/registry"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// runKey holds what Explorer starts when this user signs in. A user who never signed in has none yet.
	runKey = `Software\Microsoft\Windows\CurrentVersion\Run`
	// RunName is the value of gasho-hub there.
	RunName = "GashoHub"

	// stopping is how long the keeper and its gasho-hub have to end (keeper.Options.Stopping, and a little more).
	stopping = 30 * time.Second
	// starting is how long the keeper has to run once started.
	starting = 20 * time.Second
)

// register has the sign-in start gasho-hub with the service's file.
func register(file string) error {
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	program, err := keeperOf(string(text))
	if err != nil {
		return err
	}
	if !install.IsFile(program) {
		return fmt.Errorf("%s is not there", program)
	}
	command, err := SignInCommand(file, string(text))
	if err != nil {
		return err
	}
	k, _, err := registry.CreateKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer k.Close()
	return k.SetStringValue(RunName, command)
}

func unregister() error {
	k, err := registry.OpenKey(registry.CURRENT_USER, runKey, registry.SET_VALUE)
	if errors.Is(err, registry.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	defer k.Close()
	if err := k.DeleteValue(RunName); err != nil && !errors.Is(err, registry.ErrNotExist) {
		return err
	}
	return nil
}

// Remove takes the service away: the sign-in starts gasho-hub no more, and the one of the folder root ends.
func Remove(root string) error { return errors.Join(unregister(), stop(root)) }

// stop has the keeper of root end, with its gasho-hub.
func stop(root string) error {
	wait := func(d time.Duration, each func(pid int)) bool {
		for until := time.Now().Add(d); ; time.Sleep(100 * time.Millisecond) {
			pid, runs := keeper.Pid(root)
			if !runs && !keeper.Running(root) {
				return true
			}
			if runs {
				each(pid)
			}
			if !time.Now().Before(until) {
				return false
			}
		}
	}
	told := 0
	if wait(stopping, func(pid int) {
		// One that only starts does not wait to be told yet.
		if told != pid && sys.TellToEnd(pid) == nil {
			told = pid
		}
	}) {
		return nil
	}
	// Its gasho-hub ends with it (a Job Object).
	if wait(5*time.Second, func(pid int) {
		if h, err := windows.OpenProcess(windows.PROCESS_TERMINATE, false, uint32(pid)); err == nil {
			_ = windows.TerminateProcess(h, 1)
			windows.CloseHandle(h)
		}
	}) {
		return nil
	}
	return errors.New("the gasho-hub that runs did not end")
}

// startAgain starts what the sign-in starts, as it does: with the environment Windows makes for this user, and not this
// shell's, and apart from this process.
func startAgain(file string) error {
	root := filepath.Dir(file)
	if err := stop(root); err != nil {
		return err
	}
	text, err := os.ReadFile(file)
	if err != nil {
		return err
	}
	program, err := keeperOf(string(text))
	if err != nil {
		return err
	}
	c := exec.Command(program, file)
	c.Dir = install.HomeDir()
	c.Env = userEnvironment()
	if err := sys.StartApart(c); err != nil {
		return err
	}
	for until := time.Now().Add(starting); !keeper.Running(root); time.Sleep(50 * time.Millisecond) {
		if !time.Now().Before(until) {
			return fmt.Errorf("%s did not start", program)
		}
	}
	return nil
}

// userEnvironment is the environment of a program this user's sign-in starts; this process's when Windows does not say
// it.
func userEnvironment() []string {
	var token windows.Token
	if err := windows.OpenProcessToken(windows.CurrentProcess(), windows.TOKEN_QUERY|windows.TOKEN_DUPLICATE|windows.TOKEN_IMPERSONATE, &token); err != nil {
		return os.Environ()
	}
	defer token.Close()
	env, err := token.Environ(false)
	if err != nil || len(env) == 0 {
		return os.Environ()
	}
	return env
}
