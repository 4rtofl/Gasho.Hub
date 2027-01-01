// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package service

import (
	"bytes"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
	"github.com/4rtofl/Gasho.Hub/go/internal/keeper"
)

// The service on Windows (4rtofl/Gasho.Epic#1565): no Windows service, which takes an administrator to add and runs
// outside the user's session, but what Explorer starts at the sign-in. The files and the commands are written here, for
// the tests of every system; what does them is in signin_windows.go.

// keeperFile is the service's file: what the keeper runs (keeper.Service). PATH is the user's, as Windows has it at the
// sign-in.
func keeperFile(o Input) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	e.SetIndent("", "  ")
	_ = e.Encode(keeper.Service{Argv: append(append([]string{}, o.Argv...), "start"), Cwd: o.Cwd})
	return b.String()
}

func keeperArgv(text string) ([]string, bool) {
	var s keeper.Service
	if json.Unmarshal([]byte(text), &s) != nil || len(s.Argv) == 0 {
		return nil, false
	}
	return s.Argv, true
}

// keeperOf is the keeper beside the gasho-hub that text, the service's file, runs.
func keeperOf(text string) (string, error) {
	argv, ok := keeperArgv(text)
	if !ok {
		return "", errors.New("the service's file says nothing to run")
	}
	return filepath.Join(filepath.Dir(argv[0]), install.Keeper), nil
}

// SignInCommand is what the sign-in starts: the keeper, with the service's file (file, which has text).
func SignInCommand(file, text string) (string, error) {
	program, err := keeperOf(text)
	if err != nil {
		return "", err
	}
	return fmt.Sprintf(`"%s" "%s"`, program, file), nil
}

func signInSteps(file string, start bool) []Step {
	steps := []Step{{What: "registering the start at the sign-in", Do: func() error { return register(file) }}}
	if start {
		steps = append(steps, startStep(file))
	}
	return steps
}

// startStep starts gasho-hub with the service's file, in place of the one that runs.
func startStep(file string) Step {
	return Step{What: "starting gasho-hub", Do: func() error { return startAgain(file) }}
}
