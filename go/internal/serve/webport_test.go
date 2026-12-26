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

// The staging stage starts gasho-hub, then gasho-web on its port, with nothing of it where Installed looks
// (4rtofl/Gasho.Epic infra/staging/container/entrypoint.sh): the port is left to it.
func TestGashoWebsPortIsTakenButNotInTheStagingStage(t *testing.T) {
	// No gasho-web on this machine: taken at once.
	home := t.TempDir()
	t.Setenv("HOME", home)
	for _, name := range []string{"XDG_CONFIG_HOME", "XDG_DATA_HOME", "GASHO_WEB_HOME"} {
		t.Setenv(name, "")
	}
	for _, staging := range []bool{false, true} {
		t.Run("staging "+strconv.FormatBool(staging), func(t *testing.T) {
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
				takeWebPort(ctx, config.Config{Host: "127.0.0.1", Port: 1, Staging: staging}, port, http.NotFoundHandler())
			}()
			defer func() {
				stop()
				<-ended
			}()
			if staging {
				select {
				case <-ended:
				case <-time.After(5 * time.Second):
					t.Fatal("it looks for the port in the staging stage")
				}
				return
			}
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
		})
	}
}
