// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package plugins

import "testing"

// fakeProgram is where the fake gh of a test is: the shell script it writes in file.
func fakeProgram(_ *testing.T, file, _ string) string { return file }
