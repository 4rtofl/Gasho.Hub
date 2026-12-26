// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package serve

import (
	"context"
	"net"
	"net/http"
	"strconv"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/config"
)

// The port gasho-web had is taken when no gasho-web is on this machine.
func TestGashoWebsPortIsTaken(t *testing.T) {
	// No gasho-web on this machine: taken at once.
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "GASHO_WEB_HOME"} {
		t.Setenv(name, "")
	}
	held, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	port := held.Addr().(*net.TCPAddr).Port
	held.Close()
	ctx, stop := context.WithCancel(context.Background())
	ended := make(chan struct{})
	go func() {
		defer close(ended)
		takeWebPort(ctx, config.Config{Host: "127.0.0.1", Port: 1}, port, http.NotFoundHandler())
	}()
	defer func() {
		stop()
		<-ended
	}()
	for until := time.Now().Add(5 * time.Second); ; time.Sleep(20 * time.Millisecond) {
		conn, err := net.Dial("tcp", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			conn.Close()
			return
		}
		if time.Now().After(until) {
			t.Fatal("the port was not taken")
		}
	}
}
