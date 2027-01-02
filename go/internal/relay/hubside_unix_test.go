// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package relay_test

import (
	"io"
	"net"
	"os"
)

// hubSide is where gasho-hub talks with gasho-plugin-host: a socket at its fd 3.
func hubSide() (io.ReadWriter, error) { return net.FileConn(os.NewFile(3, "gasho-hub")) }
