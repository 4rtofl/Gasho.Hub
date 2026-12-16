// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package ws

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math/rand/v2"
	"net"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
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

// counted is a connection that counts the bytes read from it.
type counted struct {
	net.Conn
	read *atomic.Int64
}

func (c counted) Read(b []byte) (int, error) {
	n, err := c.Conn.Read(b)
	c.read.Add(int64(n))
	return n, err
}

// wire is a peer that offered permessage-deflate as it was dialed: the extensions it was answered with, and the bytes
// read from its connection so far (the handshake's, and the frames of the messages, as they came).
type wire struct {
	conn       *websocket.Conn
	extensions string
	read       *atomic.Int64
}

// dialWire dials path of s, offering permessage-deflate as mode says.
func dialWire(t *testing.T, s *httptest.Server, path string, mode websocket.CompressionMode) *wire {
	t.Helper()
	read := &atomic.Int64{}
	dialer := &net.Dialer{}
	client := &http.Client{Transport: &http.Transport{DialContext: func(ctx context.Context, network, addr string) (net.Conn, error) {
		c, err := dialer.DialContext(ctx, network, addr)
		if err != nil {
			return nil, err
		}
		return counted{c, read}, nil
	}}}
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	conn, res, err := websocket.Dial(ctx, "ws"+strings.TrimPrefix(s.URL, "http")+path, &websocket.DialOptions{HTTPClient: client, CompressionMode: mode})
	if err != nil {
		t.Fatal(err)
	}
	conn.SetReadLimit(MaxMessage)
	t.Cleanup(func() { conn.CloseNow() })
	return &wire{conn: conn, extensions: res.Header.Get("Sec-WebSocket-Extensions"), read: read}
}

// next asks for the next message, and reads it: it, and how many bytes of the connection it took. Nothing is sent
// before it is asked for, so that none of what is counted is another message's.
func (w *wire) next(t *testing.T) ([]byte, int64) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	before := w.read.Load()
	if err := w.conn.Write(ctx, websocket.MessageText, []byte("next")); err != nil {
		t.Fatal(err)
	}
	_, data, err := w.conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	return data, w.read.Load() - before
}

// sending is a relay that sends each connection the messages, one each time its peer says "next"; to anything else
// the peer sends, it answers with its size as read (inflated where it was compressed), as JSON.
func sending(messages ...[]byte) *Relay {
	return &Relay{Serve: func(ctx context.Context, conn *websocket.Conn, _ Kind, _ *http.Request) {
		queue := messages
		for {
			_, data, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var answer []byte
			if string(data) == "next" && len(queue) > 0 {
				answer, queue = queue[0], queue[1:]
			} else {
				answer, _ = json.Marshal(map[string]any{"type": "read", "bytes": len(data)})
			}
			if conn.Write(ctx, websocket.MessageText, answer) != nil {
				return
			}
		}
	}}
}

// machine is a working server's machine of 58 sessions, as gasho-hub sends it whole (the message machine): about 72
// KB, with ids, paths, titles and numbers that differ from session to session as a real one's do.
func machine() []byte {
	r := rand.New(rand.NewPCG(924, 278))
	hex := func(n int) string {
		const digits = "0123456789abcdef"
		b := make([]byte, n)
		for i := range b {
			b[i] = digits[r.IntN(16)]
		}
		return string(b)
	}
	uuid := func() string { return hex(8) + "-" + hex(4) + "-" + hex(4) + "-" + hex(4) + "-" + hex(12) }
	repos := []string{"Gasho.Hub", "Gasho.Web", "Gasho.Daemon", "Gasho.GPUI", "Gasho.Mobile", "Gasho.Epic", "Bobert", "dotfiles"}
	words := []string{"画面", "接続", "圧縮", "試験", "直す", "足す", "遅い", "一覧", "端末", "通知", "fix", "review", "CI", "PR", "release", "worktree", "sessions", "hub", "transcript", "の", "を", "で", "に"}
	prompts := []string{
		"4rtofl/Gasho.Hub#%d を実装し、sub PR にしてマージまで進めてください。親の Epic を読んでから直す。",
		"CI が落ちたので gh run view --log-failed で読んで直してください (#%d)。main と衝突したら取り込む。",
		"レビューの指摘を直して、試験を足してください (#%d)。手元では軽い確かめだけを流す。",
		"画面の写しを撮って #%d の PR に貼ってください。UI/UX の変更は無い。",
		"#%d の作業を続けてください。終わったら親のセッションに報告する。",
	}
	activities := []string{"Bash: gh pr checks %d --watch --interval 60", "Edit: go/internal/ws/ws.go", "Read: docs/sessions.md", "Grep: CompressionMode", "Bash: gofmt -l go"}
	replies := []string{
		"試験を足し、CI に流しました。go の job が通るのを待っています。",
		"main を取り込み、衝突を直しました。もう一度チェックを待ちます。",
		"PR を出しました。必須のチェックが通ると自動でマージされます。",
		"指摘のとおり、数え方は縮める前のバイトのままにしました。",
		"手元では gofmt -l go だけを流し、ほかは CI に任せます。",
	}
	statuses := []string{"idle", "busy", "waiting", "idle", "idle"}
	sessions := make([]any, 0, 58)
	for range 58 {
		repo := repos[r.IntN(len(repos))]
		title := ""
		for range 3 + r.IntN(6) {
			title += words[r.IntN(len(words))]
		}
		issue := 100 + r.IntN(900)
		start := int64(1_765_000_000_000) + r.Int64N(1_000_000_000)
		tokens := map[string]any{"input": r.IntN(200_000), "output": r.IntN(80_000), "cacheRead": r.IntN(5_000_000), "cacheCreation": r.IntN(400_000)}
		hours := []any{}
		for h := range 4 + r.IntN(8) {
			hours = append(hours, []any{start/3_600_000 + int64(h), map[string]any{"input": r.IntN(50_000), "output": r.IntN(20_000), "cacheRead": r.IntN(900_000)}})
		}
		s := map[string]any{
			"sessionId":  uuid(),
			"cwd":        fmt.Sprintf("/home/rg/repos/%s-worktrees/%d-%s", repo, issue, hex(6)),
			"branch":     fmt.Sprintf("feat/%d-%s", issue, hex(6)),
			"title":      title,
			"lastPrompt": fmt.Sprintf(prompts[r.IntN(len(prompts))], issue),
			"lastReply":  replies[r.IntN(len(replies))],
			"activity":   strings.Replace(activities[r.IntN(len(activities))], "%d", fmt.Sprint(issue), 1),
			"status":     statuses[r.IntN(len(statuses))],
			"agent":      []string{"claude", "codex"}[r.IntN(2)],
			"model":      []string{"claude-opus-5-5", "claude-sonnet-5-5", "gpt-5.3-codex"}[r.IntN(3)],
			"managed":    r.IntN(4) != 0,
			"rcMode":     "server",
			"terminal":   repo + "-" + hex(4),
			"startedAt":  start,
			"updatedAt":  start + r.Int64N(10_000_000),
			"tokens":     tokens,
			"tokenHours": hours,
			"prLinks":    []any{fmt.Sprintf("https://github.com/4rtofl/%s/pull/%d", repo, 1+r.IntN(1000))},
		}
		if s["status"] != "idle" {
			s["work"] = map[string]any{"startedAt": start + r.Int64N(1_000_000), "outputTokens": r.IntN(80_000)}
		}
		sessions = append(sessions, s)
	}
	b, _ := json.Marshal(map[string]any{"type": "machine", "machine": map[string]any{
		"id": uuid(), "name": "ubuntu", "online": true, "daemonVersion": "1.92.0", "sessionsSeq": 4127,
		"capabilities": map[string]any{"canLaunch": true, "canTerminal": true}, "sessions": sessions,
	}})
	return b
}

// A browser's page that offers permessage-deflate is answered with it, and sent each message of 1 KB or more
// compressed: the whole machine (72 KB) takes a third of its bytes or less, and is read as it was sent; what the page
// sends compressed is read too. A smaller message is not compressed (4rtofl/Gasho.Hub#278).
func TestAPageThatOffersPermessageDeflateIsSentTheMachineCompressed(t *testing.T) {
	whole := machine()
	if len(whole) < 64<<10 || len(whole) > 80<<10 {
		t.Fatalf("the machine is %d bytes, not about 72 KB", len(whole))
	}
	small := bytes.Repeat([]byte("a"), CompressionThreshold-100)
	s := httptest.NewServer(sending(whole, small))
	defer s.Close()

	page := dialWire(t, s, "/ws/client", websocket.CompressionNoContextTakeover)
	if !strings.HasPrefix(page.extensions, "permessage-deflate") {
		t.Fatalf("Sec-WebSocket-Extensions: %q", page.extensions)
	}
	got, n := page.next(t)
	if !bytes.Equal(got, whole) {
		t.Fatalf("the machine read is %d bytes, not the %d sent", len(got), len(whole))
	}
	if n*3 > int64(len(whole)) {
		t.Fatalf("the machine of %d bytes took %d bytes, more than a third", len(whole), n)
	}
	t.Logf("the machine of %d bytes took %d bytes (%.1f times smaller)", len(whole), n, float64(len(whole))/float64(n))
	if got, n := page.next(t); !bytes.Equal(got, small) || n < int64(len(small)) {
		t.Fatalf("a message of %d bytes took %d bytes (read %d)", len(small), n, len(got))
	}

	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := page.conn.Write(ctx, websocket.MessageText, whole); err != nil {
		t.Fatal(err)
	}
	_, read, err := page.conn.Read(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if want := fmt.Sprintf(`{"bytes":%d,"type":"read"}`, len(whole)); string(read) != want {
		t.Fatalf("read: %s, want %s", read, want)
	}
}

// A page that does not offer permessage-deflate, and gasho-daemon and gasho-senju whatever they offer, are answered
// without it, and sent what was sent before: every byte of the machine.
func TestWhatDoesNotOfferItAndTheWorkingServersAreNotCompressed(t *testing.T) {
	whole := machine()
	s := httptest.NewServer(sending(whole))
	defer s.Close()
	for _, c := range []struct {
		path string
		mode websocket.CompressionMode
	}{
		{"/ws/client", websocket.CompressionDisabled},
		{"/ws/daemon", websocket.CompressionDisabled},
		{"/ws/daemon", websocket.CompressionNoContextTakeover},
		{"/ws/daemon", websocket.CompressionContextTakeover},
		{"/ws/senju", websocket.CompressionNoContextTakeover},
	} {
		peer := dialWire(t, s, c.path, c.mode)
		if peer.extensions != "" {
			t.Errorf("%s offering %d: Sec-WebSocket-Extensions %q", c.path, c.mode, peer.extensions)
		}
		got, n := peer.next(t)
		if !bytes.Equal(got, whole) || n < int64(len(whole)) {
			t.Errorf("%s offering %d: the machine of %d bytes took %d bytes (read %d)", c.path, c.mode, len(whole), n, len(got))
		}
		peer.conn.CloseNow()
	}
}
