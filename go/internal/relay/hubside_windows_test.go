// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package relay_test

import (
	"io"
	"os"
)

// hubSide is where gasho-hub talks with gasho-plugin-host: its standard input and output, as on Windows a program is
// given no other (4rtofl/Gasho.Daemon#640).
func hubSide() (io.ReadWriter, error) {
	return struct {
		io.Reader
		io.Writer
	}{os.Stdin, os.Stdout}, nil
}
