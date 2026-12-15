// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package port

import (
	"errors"
	"net"
	"testing"
)

func TestAPortAnotherProgramHasIsNotTaken(t *testing.T) {
	// Another program on 0.0.0.0, IPv4 alone: macOS lets [::] open beside it, which Listen must not.
	other, err := net.Listen("tcp4", "0.0.0.0:0")
	if err != nil {
		t.Fatal(err)
	}
	defer other.Close()
	p := other.Addr().(*net.TCPAddr).Port
	for _, host := range []string{"0.0.0.0", "", "127.0.0.1"} {
		if !Answered(host, p) || !InUse(host, p) {
			t.Errorf("%q: not in use", host)
		}
		if _, err := Listen(host, p); !errors.Is(err, ErrInUse) {
			t.Errorf("%q: %v", host, err)
		}
	}
	other.Close()
	l, err := Listen("0.0.0.0", p)
	if err != nil {
		t.Fatalf("a free port: %v", err)
	}
	defer l.Close()
	if InUse("127.0.0.1", p) == false {
		t.Error("the port it has is not in use")
	}
}
