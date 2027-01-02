// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package push

import (
	"bytes"
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
)

// The address of a subscription is a secret of its browser, and a push service may answer with anything: of a message
// that could not be sent, the log has the host and how it failed.
func TestWhatCouldNotBeSentIsLoggedWithoutItsAddress(t *testing.T) {
	ctx := hubDB(t)
	p, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	ua, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	release := make(chan struct{})
	service := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasSuffix(r.URL.Path, "/hangs") {
			<-release
		}
		w.WriteHeader(http.StatusInternalServerError)
		_, _ = w.Write([]byte("diagnosis: private-answer of " + r.URL.Path))
	}))
	defer service.Close()
	defer close(release)
	gone := httptest.NewServer(http.NotFoundHandler())
	gone.Close()
	p256dh, authKey := b64.EncodeToString(ua.PublicKey().Bytes()), b64.EncodeToString(authSecret)
	for name, c := range map[string]struct{ endpoint, p256dh, want string }{
		"an answer":   {service.URL + "/private-path", p256dh, "500"},
		"a time-out":  {service.URL + "/private-path/hangs", p256dh, "timed out"},
		"no service":  {gone.URL + "/private-path", p256dh, "refused"},
		"no host":     {"http://push.invalid/private-path", p256dh, "host"},
		"a bad key":   {service.URL + "/private-path", "private-key", "encrypt"},
		"no address":  {"private-path\x7f://", p256dh, ""},
		"no HTTP URL": {"private-path:x", p256dh, ""},
	} {
		t.Run(name, func(t *testing.T) {
			var log bytes.Buffer
			restore := hublog.WriteTo(&log)
			ctx, cancel := context.WithTimeout(ctx, 500*time.Millisecond)
			p.sendTo(ctx, Subscription{Endpoint: c.endpoint, P256dh: c.p256dh, Auth: authKey}, []byte("{}"))
			cancel()
			restore()
			said := log.String()
			if !strings.Contains(said, c.want) || !strings.Contains(said, "web push: ") || strings.Contains(said, "private-") {
				t.Errorf("%q", said)
			}
			if u, err := url.Parse(c.endpoint); err == nil && !strings.Contains(said, u.Host) {
				t.Errorf("no host: %q", said)
			}
		})
	}
}
