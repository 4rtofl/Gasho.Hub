// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package ws

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/coder/websocket"
)

func TestOriginsAsNewURLReadsTheirHost(t *testing.T) {
	for origin, want := range map[string]string{
		"http://evil.example":      "evil.example",
		"http://127.0.0.1:7740":    "127.0.0.1:7740",
		"https://Host:443/x":       "host",
		"http://user@host:80":      "host",
		"https://[::1]:443":        "[::1]",
		"ftp://host:21":            "host:21",
		"http://gasho.local:8080/": "gasho.local:8080",
	} {
		if got, ok := URLHost(origin); !ok || got != want {
			t.Errorf("%s: %q %v, want %q", origin, got, ok, want)
		}
	}
	for _, origin := range []string{"nonsense", "://host", "http://", "h t://host"} {
		if got, ok := URLHost(origin); ok {
			t.Errorf("%s: %q", origin, got)
		}
	}
}

// Once the server stops (Wait), a WebSocket asked for is refused with 503, and Wait still ends when the connections
// open before it end: none is added while Wait waits.
func TestNoConnectionIsTakenOnceStopping(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	relay := &Relay{Context: ctx}
	s := httptest.NewServer(relay)
	defer s.Close()
	url := "ws" + strings.TrimPrefix(s.URL, "http") + "/ws/daemon"
	open, _, err := websocket.Dial(context.Background(), url, nil)
	if err != nil {
		t.Fatal(err)
	}
	defer open.CloseNow()
	waited := make(chan error, 1)
	go func() { waited <- relay.Wait(context.Background()) }()
	for {
		relay.mu.Lock()
		stopping := relay.stopping
		relay.mu.Unlock()
		if stopping {
			break
		}
		time.Sleep(time.Millisecond)
	}
	if _, res, err := websocket.Dial(context.Background(), url, nil); err == nil || res == nil || res.StatusCode != http.StatusServiceUnavailable {
		t.Fatalf("a connection while stopping: %v %v", res, err)
	}
	cancel()
	select {
	case err := <-waited:
		if err != nil {
			t.Fatal(err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("Wait did not end")
	}
}
