// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package selfupdate

import (
	"fmt"
	"os"
	"testing"
)

// program writes the gasho-hub of a release at file: a script (releaseIn).
func program(t *testing.T, file, says string, dbFails bool) {
	t.Helper()
	db := `[ -f "$2" ] || exit 3; echo ok`
	if dbFails {
		db = "echo 'no such column: x' >&2; exit 1"
	}
	script := fmt.Sprintf("#!/bin/sh\ncase \"$1\" in version) echo %s ;; check-db) %s ;; esac\n", says, db)
	must(t, os.WriteFile(file, []byte(script), 0o755))
}
