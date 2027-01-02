// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package selfupdate

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/install"
)

// saysMark is before what a gasho-hub of these tests says, at the end of its file.
const saysMark = "\nGASHO-TEST-SAYS:"

type saying struct {
	Version string `json:"version"`
	DBFails bool   `json:"dbFails"`
}

// program writes the gasho-hub of a release at file (releaseIn): Windows runs no script as a program, so it is this test
// binary, with what it says after its end.
func program(t *testing.T, file, says string, dbFails bool) {
	t.Helper()
	self, err := os.ReadFile(os.Args[0])
	must(t, err)
	what, err := json.Marshal(saying{says, dbFails})
	must(t, err)
	must(t, os.WriteFile(file, append(append(self, saysMark...), what...), 0o755))
}

func TestMain(m *testing.M) {
	if exe, err := os.Executable(); err == nil && strings.EqualFold(filepath.Base(exe), install.Program) {
		os.Exit(asGashoHub(exe))
	}
	os.Exit(m.Run())
}

func asGashoHub(exe string) int {
	self, err := os.ReadFile(exe)
	if err != nil {
		return 9
	}
	var s saying
	if err := json.Unmarshal(self[bytes.LastIndex(self, []byte(saysMark))+len(saysMark):], &s); err != nil {
		return 9
	}
	switch os.Args[1] {
	case "version":
		fmt.Println(s.Version)
	case "check-db":
		if s.DBFails {
			fmt.Fprintln(os.Stderr, "no such column: x")
			return 1
		}
		if _, err := os.Stat(os.Args[2]); err != nil {
			return 3
		}
		fmt.Println("ok")
	}
	return 0
}
