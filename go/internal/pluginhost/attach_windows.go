// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package pluginhost

import (
	"errors"
	"io"
	"os/exec"
)

// attach has cmd talk over its standard input and output: a process of Windows is given no other file
// (4rtofl/Gasho.Daemon#640).
func attach(cmd *exec.Cmd) (talk, error) {
	in, err := cmd.StdinPipe()
	if err != nil {
		return talk{}, err
	}
	out, err := cmd.StdoutPipe()
	if err != nil {
		in.Close()
		return talk{}, err
	}
	return talk{conn: pipes{out, in}, hangUp: func() { _ = in.Close() }}, nil
}

// pipes are the two as one.
type pipes struct {
	io.ReadCloser
	in io.WriteCloser
}

func (p pipes) Write(b []byte) (int, error) { return p.in.Write(b) }

func (p pipes) Close() error { return errors.Join(p.in.Close(), p.ReadCloser.Close()) }
