// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package catalog

import (
	"fmt"
	"os"
	"path/filepath"
	"testing"
)

// fakeGhEnv has the test binary be gh, as Windows runs no shell script: the folder of its releases.
const fakeGhEnv = "GASHO_FAKE_GH"

func TestMain(m *testing.M) {
	if store, ok := os.LookupEnv(fakeGhEnv); ok && len(os.Args) > 1 && os.Args[1] == "release" {
		if err := fakeGhRun(store, os.Args[1:]); err != nil {
			fmt.Fprint(os.Stderr, err)
			os.Exit(1)
		}
		os.Exit(0)
	}
	os.Exit(m.Run())
}

// fakeGhRun is `gh release download <release> --repo <repo> --pattern <file> --output <to>`, from store; with none, it
// fails.
func fakeGhRun(store string, args []string) error {
	if store == "" || os.Getenv("GH_PROMPT_DISABLED") != "1" {
		return fmt.Errorf("")
	}
	data, err := os.ReadFile(filepath.Join(store, args[2], args[6]))
	if err != nil {
		return fmt.Errorf("release not found")
	}
	return os.WriteFile(args[8], data, 0o644)
}

// fakeProgram is where the fake gh of a test is: a copy of this binary, as file.exe, with the releases in store.
func fakeProgram(t *testing.T, file, store string) string {
	t.Helper()
	t.Setenv(fakeGhEnv, store)
	program, err := os.Executable()
	if err != nil {
		t.Fatal(err)
	}
	data, err := os.ReadFile(program)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(file+".exe", data, 0o755); err != nil {
		t.Fatal(err)
	}
	return file + ".exe"
}
