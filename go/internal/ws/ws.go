// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package ws is the WebSocket relay of gasho-hub (/ws/daemon for the working servers, /ws/client for the browsers,
// /ws/senju for the Senjus),
// put in front of the Laravel Go application as plain net/http: Laravel Go offers WebSockets only as Reverb (the
// Pusher protocol), and its own WebSocket code is internal. This package does not depend on Laravel Go. The library
// is github.com/coder/websocket.
// It takes the connections and runs each until it closes; what the relay says on them is package relay's.
package ws

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"sync"

	"github.com/coder/websocket"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// MaxMessage is the largest message, as the TypeScript gasho-hub's ws (maxPayload) and the Rust gasho-hub take: 16 MB.
// coder/websocket limits the bytes of a message as read, inflated where it was compressed.
const MaxMessage = 16 * 1024 * 1024

// CompressionThreshold is the smallest message compressed on /ws/client: the small ones (presence, pong) are not.
const CompressionThreshold = 1024

// Kind says which side a connection is.
type Kind int

const (
	// Daemon is a working server's gasho-daemon (/ws/daemon).
	Daemon Kind = iota
	// Client is a browser (/ws/client).
	Client
	// Senju is a gasho-senju (/ws/senju; the Beta feature senju, docs/senju.md).
	Senju
)

// Serve runs one connection until it closes. ctx ends when the server stops.
type Serve func(ctx context.Context, conn *websocket.Conn, kind Kind, r *http.Request)

// Relay answers the requests to open a WebSocket.
type Relay struct {
	// Serve runs each connection; Hold when nil.
	Serve Serve
	// Context, when it ends, ends every connection (the server stops); none when nil.
	Context context.Context
	// Permits says whether a page of origin may open /ws/client on host (the request's Host): package origins's
	// Policy.Permits. When nil, only gasho-hub's own origin may.
	Permits func(origin, host string) bool

	mu sync.Mutex
	// stopping is set by Wait: no connection is taken after it, so that none is added while Wait waits.
	stopping    bool
	connections sync.WaitGroup
}

// Wait stops taking connections (503 to any asked for after it), and waits until every connection has ended, or ctx
// ends (and says why).
func (relay *Relay) Wait(ctx context.Context) error {
	relay.mu.Lock()
	relay.stopping = true
	relay.mu.Unlock()
	done := make(chan struct{})
	hublog.Go(func() {
		relay.connections.Wait()
		close(done)
	})
	select {
	case <-done:
		return nil
	case <-ctx.Done():
		return context.Cause(ctx)
	}
}

// ServeHTTP takes /ws/daemon, /ws/client and /ws/senju; any other path is refused with 403, as the Rust gasho-hub
// refuses it. /ws/senju is as /ws/daemon: Origin is not looked at.
func (relay *Relay) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	var kind Kind
	switch r.URL.Path {
	case "/ws/daemon":
		kind = Daemon
	case "/ws/senju":
		kind = Senju
	case "/ws/client":
		// Cross-site WebSocket hijacking guard; the SameSite=Strict cookie is the main protection. A browser always
		// sends Origin; a request without one is not a browser's page.
		if origin := r.Header.Get("Origin"); origin != "" && !relay.permits(origin, r.Host) {
			hublog.Refused(r.RemoteAddr, "the connection of a page", fmt.Sprintf("its origin (%q) is not allowed", origin))
			w.WriteHeader(http.StatusForbidden)
			return
		}
		kind = Client
	default:
		w.WriteHeader(http.StatusForbidden)
		return
	}
	// The TypeScript gasho-hub does not check Origin on /ws/daemon (it limits who may connect by their address,
	// netallow.ts), and coder/websocket refuses another origin by default: skipped here to keep the same behavior.
	relay.mu.Lock()
	if relay.stopping {
		relay.mu.Unlock()
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	relay.connections.Add(1)
	relay.mu.Unlock()
	defer relay.connections.Done()
	conn, err := websocket.Accept(w, r, acceptOptions(kind))
	if err != nil {
		return
	}
	defer conn.CloseNow()
	conn.SetReadLimit(MaxMessage)
	ctx, cancel := context.WithCancel(r.Context())
	defer cancel()
	if relay.Context != nil {
		defer context.AfterFunc(relay.Context, cancel)()
	}
	serve := relay.Serve
	if serve == nil {
		serve = Hold
	}
	serve(ctx, conn, kind, r)
}

// acceptOptions are how a connection of kind is taken. A browser's page (/ws/client) is far from gasho-hub (over the
// tailnet), and is sent JSON of tens of KB at a time (the whole machine, a page of the transcript): permessage-deflate
// is agreed on with a page that offers it, each message of CompressionThreshold or more compressed on its own
// (CompressionNoContextTakeover: the 1.2 MB flate.Writer is taken from a pool only while a message is written, and none
// is held for the connection; the 32 KB window kept across messages would do little for a whole machine of 72 KB). A
// page that does not offer it is sent what it was before. gasho-daemon and gasho-senju (tungstenite) do not offer it,
// and are not compressed for whatever they offer (4rtofl/Gasho.Epic#924). What a connection has queued is counted in
// the bytes before they are compressed (package relay).
func acceptOptions(kind Kind) *websocket.AcceptOptions {
	opts := &websocket.AcceptOptions{InsecureSkipVerify: true, CompressionMode: websocket.CompressionDisabled}
	if kind == Client {
		opts.CompressionMode = websocket.CompressionNoContextTakeover
		opts.CompressionThreshold = CompressionThreshold
	}
	return opts
}

func (relay *Relay) permits(origin, host string) bool {
	if relay.Permits != nil {
		return relay.Permits(origin, host)
	}
	h, ok := URLHost(origin)
	return ok && h == host
}

// Hold reads (and drops) what the peer sends until the connection closes.
func Hold(ctx context.Context, conn *websocket.Conn, _ Kind, _ *http.Request) {
	for {
		if _, _, err := conn.Read(ctx); err != nil {
			return
		}
	}
}

// URLHost is the host (and port, unless it is the scheme's own) of an origin, as `new URL(origin).host` gives it.
func URLHost(origin string) (string, bool) {
	scheme, rest, ok := strings.Cut(origin, "://")
	if !ok || scheme == "" {
		return "", false
	}
	scheme = strings.ToLower(scheme)
	for _, c := range scheme {
		if !(c >= 'a' && c <= 'z' || c >= '0' && c <= '9' || strings.ContainsRune("+-.", c)) {
			return "", false
		}
	}
	authority := rest
	if i := strings.IndexAny(rest, "/?#"); i >= 0 {
		authority = rest[:i]
	}
	if i := strings.LastIndexByte(authority, '@'); i >= 0 {
		authority = authority[i+1:]
	}
	authority = strings.ToLower(authority)
	if authority == "" {
		return "", false
	}
	var port string
	switch scheme {
	case "http", "ws":
		port = ":80"
	case "https", "wss":
		port = ":443"
	}
	if port != "" && strings.HasSuffix(authority, port) && !strings.HasSuffix(authority, "]") {
		authority = strings.TrimSuffix(authority, port)
	}
	return authority, true
}
