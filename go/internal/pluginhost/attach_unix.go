// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package pluginhost

import (
	"fmt"
	"net"
	"os"
	"os/exec"
	"syscall"
)

// attach has cmd talk over a Unix socket at its fd 3.
func attach(cmd *exec.Cmd) (talk, error) {
	fds, err := syscall.Socketpair(syscall.AF_UNIX, syscall.SOCK_STREAM, 0)
	if err != nil {
		return talk{}, fmt.Errorf("socketpair: %w", err)
	}
	ours := os.NewFile(uintptr(fds[0]), "gasho-plugin-host socket")
	theirs := os.NewFile(uintptr(fds[1]), "gasho-plugin-host socket (child)")
	conn, err := net.FileConn(ours)
	ours.Close()
	if err != nil {
		theirs.Close()
		return talk{}, err
	}
	// fd 3.
	cmd.ExtraFiles = []*os.File{theirs}
	stdout, err := cmd.StdoutPipe()
	if err != nil {
		theirs.Close()
		conn.Close()
		return talk{}, err
	}
	hangUp := func() {
		if uc, ok := conn.(*net.UnixConn); ok {
			_ = uc.CloseWrite()
		} else {
			_ = conn.Close()
		}
	}
	return talk{conn: conn, hangUp: hangUp, theirs: theirs, said: stdout}, nil
}
