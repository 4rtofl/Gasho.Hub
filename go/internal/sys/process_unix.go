// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

//go:build !windows

package sys

import (
	"os/exec"
	"syscall"
)

// Group is a process started with StartGroup, and those it starts.
type Group struct{ pid int }

// StartGroup starts cmd in a process group of its own: a signal to this process's group (^C in a terminal) is not one
// to it.
func StartGroup(cmd *exec.Cmd) (*Group, error) {
	cmd.SysProcAttr = &syscall.SysProcAttr{Setpgid: true}
	if err := cmd.Start(); err != nil {
		return nil, err
	}
	return &Group{cmd.Process.Pid}, nil
}

// Kill ends them all at once (SIGKILL).
func (g *Group) Kill() { _ = syscall.Kill(-g.pid, syscall.SIGKILL) }

// Close gives back what the group holds, once its process has ended.
func (g *Group) Close() {}
