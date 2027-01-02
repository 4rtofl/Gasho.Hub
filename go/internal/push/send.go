// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package push

// The write side of Web Push: subscribing and unsubscribing (push.subscribe, push.unsubscribe), the VAPID header
// (RFC 8292), the encryption of a message (RFC 8291, aes128gcm) and its sending, with Go's standard crypto and Laravel
// Go's HTTP client (push.ts of the TypeScript gasho-hub, src/push.rs of the Rust one).

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"encoding/binary"
	"encoding/json"
	"errors"
	"io"
	"net"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"
	"unicode/utf16"

	"go.laravel.com/db"
	"go.laravel.com/httpclient"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
)

const (
	// maxPerDevice is the subscriptions kept per browser: a browser has one per Service Worker, so more are left over
	// ones.
	maxPerDevice = 5
	maxEndpoint  = 1024
	// ttlS is how long a push service keeps a message for a phone that is off (s).
	ttlS        = 24 * 3600
	sendTimeout = 15 * time.Second
	// recordSize is the record size of aes128gcm (rs): the one record is smaller.
	recordSize = 4096
)

// kindText is the lock screen's text for each kind (with the session's name as the title).
func kindText(kind string) string {
	switch kind {
	case "done":
		return "応答が終わりました"
	case "permission":
		return "確認を待っています"
	case "idle":
		return "入力を待っています"
	default:
		return "エラーで止まりました"
	}
}

// fromB64url reads base64url as Buffer.from(s, "base64url") reads it: padding and what is not of the alphabet are
// passed over, and a last lone character is dropped.
func fromB64url(s string) []byte {
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_' {
			b.WriteByte(c)
		}
	}
	clean := b.String()
	if len(clean)%4 == 1 {
		clean = clean[:len(clean)-1]
	}
	// Go's decoder, not strict, passes over the bits left over in the last character, as Buffer.from does.
	out, err := b64.DecodeString(clean)
	if err != nil {
		return nil
	}
	return out
}

// jsLen is a string's length in JavaScript: its UTF-16 units.
func jsLen(s string) int { return len(utf16.Encode([]rune(s))) }

// jsSlice is JavaScript's slice(0, n): the first n UTF-16 units (a pair cut in two is dropped).
func jsSlice(s string, n int) string {
	units := 0
	for i, r := range s {
		units += len(utf16.Encode([]rune{r}))
		if units > n {
			return s[:i]
		}
	}
	return s
}

// encodeURIComponent is JavaScript's encodeURIComponent.
func encodeURIComponent(s string) string {
	const keep = "-_.!~*'()"
	const hex = "0123456789ABCDEF"
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || strings.IndexByte(keep, c) >= 0 {
			b.WriteByte(c)
			continue
		}
		b.WriteByte('%')
		b.WriteByte(hex[c>>4])
		b.WriteByte(hex[c&15])
	}
	return b.String()
}

// CheckSubscription is a subscription a browser sent, checked (checkSubscription of push.ts): an https endpoint, and
// keys of the right sizes. ok is false when it is not one.
func CheckSubscription(v any) (endpoint, p256dh, authKey string, ok bool) {
	s, _ := v.(map[string]any)
	endpoint, isStr := s["endpoint"].(string)
	if !isStr || jsLen(endpoint) > maxEndpoint {
		return "", "", "", false
	}
	if u, err := url.Parse(endpoint); err != nil || !strings.EqualFold(u.Scheme, "https") || u.Host == "" {
		return "", "", "", false
	}
	keys, _ := s["keys"].(map[string]any)
	p256dh, okP := keys["p256dh"].(string)
	authKey, okA := keys["auth"].(string)
	if !okP || !okA || jsLen(p256dh) > 200 || jsLen(authKey) > 100 {
		return "", "", "", false
	}
	point := fromB64url(p256dh)
	if len(point) != 65 || point[0] != 4 || len(fromB64url(authKey)) != 16 {
		return "", "", "", false
	}
	return endpoint, p256dh, authKey, true
}

// CheckKinds is the kinds a browser asked for that there are, in NotificationKinds' order.
func CheckKinds(v any) []string {
	list, ok := v.([]any)
	out := []string{}
	if !ok {
		return out
	}
	for _, k := range NotificationKinds {
		for _, x := range list {
			if x == k {
				out = append(out, k)
				break
			}
		}
	}
	return out
}

// origin is a URL's origin as new URL(endpoint).origin writes it: the scheme and host in lower case, without the
// default port. (Push services have ASCII hosts; one in Unicode is not written in punycode here.)
func origin(endpoint string) (string, error) {
	u, err := url.Parse(endpoint)
	if err != nil {
		return "", err
	}
	scheme := strings.ToLower(u.Scheme)
	if u.Host == "" {
		return "", errors.New("invalid URL: no host")
	}
	host := strings.ToLower(u.Hostname())
	port := u.Port()
	if port == "443" && scheme == "https" || port == "80" && scheme == "http" {
		port = ""
	}
	if port != "" {
		return scheme + "://" + net.JoinHostPort(host, port), nil
	}
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	return scheme + "://" + host, nil
}

// signingKey is the VAPID key as an ECDSA key.
func signingKey(secret *ecdh.PrivateKey) (*ecdsa.PrivateKey, error) {
	return ecdsa.ParseRawPrivateKey(elliptic.P256(), secret.Bytes())
}

// VAPIDAuthorization is the Authorization header for a push service (RFC 8292): a JWT signed with the VAPID key, for
// the endpoint's origin, and the public key.
func VAPIDAuthorization(endpoint string, keys Keys, subject string, nowMs int64) (string, error) {
	aud, err := origin(endpoint)
	if err != nil {
		return "", err
	}
	header := b64.EncodeToString([]byte(`{"typ":"JWT","alg":"ES256"}`))
	// 12 hours, as the push services accept at most 24.
	exp := nowMs / 1000
	claims, err := json.Marshal(struct {
		Aud string `json:"aud"`
		Exp int64  `json:"exp"`
		Sub string `json:"sub"`
	}{aud, exp + 12*3600, subject})
	if err != nil {
		return "", err
	}
	body := b64.EncodeToString(claims)
	key, err := signingKey(keys.Secret)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256([]byte(header + "." + body))
	r, s, err := ecdsa.Sign(rand.Reader, key, digest[:])
	if err != nil {
		return "", err
	}
	// ES256: r and s, 32 bytes each (IEEE P1363).
	signature := make([]byte, 64)
	r.FillBytes(signature[:32])
	s.FillBytes(signature[32:])
	return "vapid t=" + header + "." + body + "." + b64.EncodeToString(signature) + ", k=" + keys.PublicKey, nil
}

// EncryptPayload encrypts a message for a subscription (RFC 8291, Content-Encoding aes128gcm, one record), with the
// ephemeral key and salt given (new ones for each message, but for tests).
func EncryptPayload(plaintext []byte, p256dh, authKey string, salt [16]byte, ephemeral *ecdh.PrivateKey) ([]byte, error) {
	uaPublic := fromB64url(p256dh)
	authSecret := fromB64url(authKey)
	ua, err := ecdh.P256().NewPublicKey(uaPublic)
	if err != nil {
		return nil, err
	}
	shared, err := ephemeral.ECDH(ua)
	if err != nil {
		return nil, err
	}
	asPublic := ephemeral.PublicKey().Bytes()
	keyInfo := "WebPush: info\x00" + string(uaPublic) + string(asPublic)
	ikm, err := hkdf.Key(sha256.New, shared, authSecret, keyInfo, 32)
	if err != nil {
		return nil, err
	}
	cek, err := hkdf.Key(sha256.New, ikm, salt[:], "Content-Encoding: aes128gcm\x00", 16)
	if err != nil {
		return nil, err
	}
	nonce, err := hkdf.Key(sha256.New, ikm, salt[:], "Content-Encoding: nonce\x00", 12)
	if err != nil {
		return nil, err
	}
	block, err := aes.NewCipher(cek)
	if err != nil {
		return nil, err
	}
	gcm, err := cipher.NewGCM(block)
	if err != nil {
		return nil, err
	}
	out := make([]byte, 0, 21+len(asPublic)+len(plaintext)+1+gcm.Overhead())
	out = append(out, salt[:]...)
	out = binary.BigEndian.AppendUint32(out, recordSize)
	out = append(out, byte(len(asPublic)))
	out = append(out, asPublic...)
	// The last (and only) record ends with the delimiter 2, without padding.
	record := append(append([]byte{}, plaintext...), 2)
	return gcm.Seal(out, nonce, record, nil), nil
}

// EncryptFor encrypts a message for a subscription, with a new salt and ephemeral key.
func EncryptFor(plaintext []byte, p256dh, authKey string) ([]byte, error) {
	var salt [16]byte
	if _, err := rand.Read(salt[:]); err != nil {
		return nil, err
	}
	ephemeral, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return nil, err
	}
	return EncryptPayload(plaintext, p256dh, authKey, salt, ephemeral)
}

// Payload is what a notification says on the lock screen.
type Payload struct {
	Title string `json:"title"`
	Body  string `json:"body"`
	Kind  string `json:"kind"`
	Tag   string `json:"tag"`
	URL   string `json:"url"`
	Badge int    `json:"badge"`
}

// PayloadOf is what a notification says on the lock screen: the session's name and what happened, nothing of the
// conversation. A plugin's notification says what its title says (written for this, without the body).
func PayloadOf(n map[string]any, label string, badge int) Payload {
	s := func(k string) string { v, _ := n[k].(string); return v }
	body := kindText(s("kind"))
	if _, ok := n["plugin"]; ok {
		body = s("title")
	}
	return Payload{
		Title: label,
		Body:  body,
		Kind:  s("kind"),
		Tag:   s("machine") + "/" + s("sessionId"),
		URL:   "/#/s/" + encodeURIComponent(s("machine")) + "/" + encodeURIComponent(s("sessionId")),
		Badge: badge,
	}
}

// ---- the subscriptions in the database ----

func saveSubscription(ctx context.Context, s Subscription, now int64) error {
	kinds, err := json.Marshal(s.Kinds)
	if err != nil {
		return err
	}
	_, err = db.Exec(ctx, `INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES (?, ?, ?, ?, ?, ?)
		ON CONFLICT(endpoint) DO UPDATE SET device_id = excluded.device_id, p256dh = excluded.p256dh,
		  auth = excluded.auth, kinds = excluded.kinds`,
		s.Endpoint, s.DeviceID, s.P256dh, s.Auth, string(kinds), now)
	return err
}

// deleteSubscription forgets a subscription, whichever browser's it is.
func deleteSubscription(ctx context.Context, endpoint string) error {
	_, err := db.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ?", endpoint)
	return err
}

// deleteSubscriptionOf forgets a subscription if it is deviceID's.
func deleteSubscriptionOf(ctx context.Context, endpoint, deviceID string) error {
	_, err := db.Exec(ctx, "DELETE FROM push_subscriptions WHERE endpoint = ? AND device_id = ?", endpoint, deviceID)
	return err
}

// Subscriptions is the subscriptions of the browsers still registered, oldest first. One left by an older Gasho
// server for a browser revoked since is not.
func Subscriptions(ctx context.Context) ([]Subscription, error) {
	rows, err := db.Select[subscriptionRow](ctx,
		`SELECT p.endpoint, p.device_id, p.p256dh, p.auth, p.kinds FROM push_subscriptions p JOIN devices d ON d.id = p.device_id
		 WHERE d.revoked_at IS NULL ORDER BY p.created_at, p.endpoint`)
	if err != nil {
		return nil, err
	}
	out := make([]Subscription, len(rows))
	for i, r := range rows {
		out[i] = r.subscription()
	}
	return out, nil
}

// ---- Push ----

// Subscribe keeps a browser's subscription (false when it is not one), and only its newest few.
func (p *Push) Subscribe(ctx context.Context, deviceID string, subscription, kinds any) (bool, error) {
	endpoint, p256dh, authKey, ok := CheckSubscription(subscription)
	if !ok {
		return false, nil
	}
	sub := Subscription{Endpoint: endpoint, DeviceID: deviceID, P256dh: p256dh, Auth: authKey, Kinds: CheckKinds(kinds)}
	if err := saveSubscription(ctx, sub, auth.NowMs()); err != nil {
		return false, err
	}
	all, err := SubscriptionsOf(ctx, deviceID)
	if err != nil {
		return false, err
	}
	for _, old := range all[:max(0, len(all)-maxPerDevice)] {
		if old.Endpoint != endpoint {
			if err := deleteSubscription(ctx, old.Endpoint); err != nil {
				return false, err
			}
		}
	}
	return true, nil
}

// Unsubscribe forgets a browser's subscription; another browser's is left (endpoint: what it sent, a string or not).
func (p *Push) Unsubscribe(ctx context.Context, deviceID string, endpoint any) error {
	if e, ok := endpoint.(string); ok {
		return deleteSubscriptionOf(ctx, e, deviceID)
	}
	return nil
}

// Notify sends a notification to every subscription that asked for its kind, but not to the browsers in onScreen (one
// of their pages is on screen), and returns when all are sent. A subscription the push service no longer knows (404,
// 410) is forgotten. ctx is the application's: the database, and Laravel Go's HTTP client.
func (p *Push) Notify(ctx context.Context, n map[string]any, label string, badge int, onScreen []string) {
	kind, _ := n["kind"].(string)
	all, err := Subscriptions(ctx)
	if err != nil {
		hublog.Warnf("web push: cannot read the subscriptions: %v", err)
		return
	}
	var subs []Subscription
	for _, s := range all {
		if contains(s.Kinds, kind) && !contains(onScreen, s.DeviceID) {
			subs = append(subs, s)
		}
	}
	if len(subs) == 0 {
		return
	}
	payload, err := json.Marshal(PayloadOf(n, label, badge))
	if err != nil {
		return
	}
	var wg sync.WaitGroup
	for _, s := range subs {
		wg.Go(func() {
			defer hublog.Crash()
			p.sendTo(ctx, s, payload)
		})
	}
	wg.Wait()
}

func contains(list []string, s string) bool {
	for _, x := range list {
		if x == s {
			return true
		}
	}
	return false
}

func (p *Push) sendTo(ctx context.Context, s Subscription, payload []byte) {
	// Of its address, the log has the host alone: the path is a secret of the browser.
	host := "a push service"
	if u, err := url.Parse(s.Endpoint); err == nil && u.Host != "" {
		host = u.Host
	}
	authorization, err := VAPIDAuthorization(s.Endpoint, p.keys, p.Subject, auth.NowMs())
	if err != nil {
		hublog.Warnf("web push: could not send to %s: cannot sign for its address", host)
		return
	}
	body, err := EncryptFor(payload, s.P256dh, s.Auth)
	if err != nil {
		hublog.Warnf("web push: could not send to %s: cannot encrypt with the browser's keys", host)
		return
	}
	res, err := httpclient.Header("authorization", authorization).
		Header("content-encoding", "aes128gcm").
		Header("ttl", strconv.Itoa(ttlS)).
		Header("urgency", "high").
		Body(body, "application/octet-stream").
		TotalTimeout(sendTimeout).
		Post(ctx, s.Endpoint)
	if err != nil {
		hublog.Warnf("web push: could not send to %s: %s", host, whyNotSent(err))
		return
	}
	switch {
	case res.Status == 404 || res.Status == 410:
		if err := deleteSubscription(ctx, s.Endpoint); err != nil {
			hublog.Warnf("web push: cannot forget a subscription: %v", err)
		}
		hublog.Logf("web push: %s no longer knows a subscription (%d); forgot it", host, res.Status)
	case res.Status < 200 || res.Status >= 300:
		// Not what it says with it, which may be anything.
		hublog.Warnf("web push: %s answered %d", host, res.Status)
	}
}

// whyNotSent is what kind of an error kept a message from being sent. The error itself has the address it was sent to.
func whyNotSent(err error) string {
	var timeout interface{ Timeout() bool }
	var dns *net.DNSError
	var certificate *tls.CertificateVerificationError
	errno, _ := sys.Errno(err)
	switch {
	case errors.Is(err, context.DeadlineExceeded), errors.As(err, &timeout) && timeout.Timeout():
		return "it timed out"
	case errors.Is(err, context.Canceled):
		return "it was cut short"
	case errors.As(err, &dns):
		return "its host was not found"
	case errno == syscall.ECONNREFUSED:
		return "the connection was refused"
	case errno == syscall.ECONNRESET, errors.Is(err, io.EOF):
		return "the connection was cut"
	case errors.As(err, &certificate):
		return "its certificate is not valid"
	}
	return "could not connect"
}
