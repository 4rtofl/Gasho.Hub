// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package push

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/ecdh"
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/binary"
	"encoding/json"
	"math/big"
	"reflect"
	"strings"
	"testing"

	"go.laravel.com/db"
)

// The example of RFC 8291 (section 5): the same keys and salt give the same message.
func TestTheExampleOfRFC8291(t *testing.T) {
	ephemeral, err := ecdh.P256().NewPrivateKey(fromB64url("yfWPiYE-n46HLnH0KqZOF1fJJU3MYrct3AELtAQ-oRw"))
	if err != nil {
		t.Fatal(err)
	}
	var salt [16]byte
	copy(salt[:], fromB64url("DGv6ra1nlYgDCS1FRnbzlw"))
	body, err := EncryptPayload([]byte("When I grow up, I want to be a watermelon"),
		"BCVxsr7N_eNgVRqvHtD0zTZsEc6-VV-JvLexhqUzORcxaOzi6-AYWXvTBHm4bjyPjs7Vd8pZGH6SRpkNtoIAiw4",
		"BTBZMqHH6r4Tts7J_aSIgg", salt, ephemeral)
	if err != nil {
		t.Fatal(err)
	}
	want := "DGv6ra1nlYgDCS1FRnbzlwAAEABBBP4z9KsN6nGRTbVYI_c7VJSPQTBtkgcy27mlmlMoZIIgDll6e3vCYLocInmYWAmS6TlzAC8wEqKK6PBru3jl7A_yl95bQpu6cVPTpK4Mqgkf1CXztLVBSt2Ks3oZwbuwXPXLWyouBWLVWGNWQexSgSxsj_Qulcy4a-fN"
	if got := b64.EncodeToString(body); got != want {
		t.Errorf("%s", got)
	}
}

// decrypt decrypts an aes128gcm message as the browser does (RFC 8291), with its key and secret.
func decrypt(t *testing.T, body []byte, ua *ecdh.PrivateKey, authSecret []byte) []byte {
	t.Helper()
	salt := body[:16]
	if rs := binary.BigEndian.Uint32(body[16:20]); rs != 4096 {
		t.Fatalf("rs %d", rs)
	}
	idlen := int(body[20])
	asPublic := body[21 : 21+idlen]
	data := body[21+idlen:]
	as, err := ecdh.P256().NewPublicKey(asPublic)
	if err != nil {
		t.Fatal(err)
	}
	shared, err := ua.ECDH(as)
	if err != nil {
		t.Fatal(err)
	}
	info := "WebPush: info\x00" + string(ua.PublicKey().Bytes()) + string(asPublic)
	ikm, _ := hkdf.Key(sha256.New, shared, authSecret, info, 32)
	cek, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: aes128gcm\x00", 16)
	nonce, _ := hkdf.Key(sha256.New, ikm, salt, "Content-Encoding: nonce\x00", 12)
	block, _ := aes.NewCipher(cek)
	gcm, _ := cipher.NewGCM(block)
	plain, err := gcm.Open(nil, nonce, data, nil)
	if err != nil {
		t.Fatal(err)
	}
	if plain[len(plain)-1] != 2 {
		t.Fatal("the last record's delimiter")
	}
	return plain[:len(plain)-1]
}

// apps/hub/test/push.test.ts:82 (4rtofl/Gasho.Legacy 3cbef57).
func TestTheEncryptionIsWhatABrowserDecrypts(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	authSecret := make([]byte, 16)
	_, _ = rand.Read(authSecret)
	p256dh, authKey := b64.EncodeToString(ua.PublicKey().Bytes()), b64.EncodeToString(authSecret)
	text, _ := json.Marshal(map[string]string{"title": "こんにちは"})
	body, err := EncryptFor(text, p256dh, authKey)
	if err != nil {
		t.Fatal(err)
	}
	if got := decrypt(t, body, ua, authSecret); !bytes.Equal(got, text) {
		t.Errorf("%s", got)
	}
	// A new salt and key each time.
	again, _ := EncryptFor(text, p256dh, authKey)
	if bytes.Equal(again[:86], body[:86]) {
		t.Error("the same salt and key")
	}
}

// verifyVAPID checks a VAPID header and gives its JWT's parts, decoded.
func verifyVAPID(t *testing.T, h, publicKey string) (header, claims map[string]any) {
	t.Helper()
	rest, ok := strings.CutPrefix(h, "vapid t=")
	if !ok {
		t.Fatalf("%s", h)
	}
	tok, k, ok := strings.Cut(rest, ", k=")
	if !ok || k != publicKey {
		t.Fatalf("%s", h)
	}
	parts := strings.Split(tok, ".")
	if len(parts) != 3 {
		t.Fatalf("%s", tok)
	}
	if err := json.Unmarshal(fromB64url(parts[0]), &header); err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(fromB64url(parts[1]), &claims); err != nil {
		t.Fatal(err)
	}
	raw := fromB64url(k)
	if len(raw) != 65 {
		t.Fatalf("k %d bytes", len(raw))
	}
	x, y := elliptic.Unmarshal(elliptic.P256(), raw) //nolint:staticcheck // a test's check of the point
	sig := fromB64url(parts[2])
	if len(sig) != 64 {
		t.Fatalf("signature %d bytes", len(sig))
	}
	digest := sha256.Sum256([]byte(parts[0] + "." + parts[1]))
	if !ecdsa.Verify(&ecdsa.PublicKey{Curve: elliptic.P256(), X: x, Y: y}, digest[:], new(big.Int).SetBytes(sig[:32]), new(big.Int).SetBytes(sig[32:])) {
		t.Error("not signed with the key")
	}
	return header, claims
}

// apps/hub/test/push.test.ts:91 (4rtofl/Gasho.Legacy 3cbef57), with the clock given.
func TestTheVAPIDHeaderIsAJWTForThePushServicesOriginSignedWithTheKeyBrowsersSubscribeWith(t *testing.T) {
	secret, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := keysOf(secret)
	// Date.UTC(2026, 10, 16)
	const now = 1_794_787_200_000
	h, err := VAPIDAuthorization("https://web.push.apple.com/QGxx/abc", keys, DefaultVAPIDSubject, now)
	if err != nil {
		t.Fatal(err)
	}
	header, claims := verifyVAPID(t, h, keys.PublicKey)
	if !reflect.DeepEqual(header, map[string]any{"typ": "JWT", "alg": "ES256"}) {
		t.Errorf("%v", header)
	}
	want := map[string]any{"aud": "https://web.push.apple.com", "exp": float64(now/1000 + 12*3600), "sub": "https://github.com/4rtofl/Gasho"}
	if !reflect.DeepEqual(claims, want) {
		t.Errorf("%v", claims)
	}
}

func TestAVAPIDTokenIsSignedForTheOrigin(t *testing.T) {
	secret, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := keysOf(secret)
	for endpoint, aud := range map[string]string{
		"https://fcm.googleapis.com:443/fcm/send/x": "https://fcm.googleapis.com",
		"https://Push.Example:8443/x":               "https://push.example:8443",
		"https://[::1]:8443/x":                      "https://[::1]:8443",
		"https://[::1]/x":                           "https://[::1]",
	} {
		h, err := VAPIDAuthorization(endpoint, keys, DefaultVAPIDSubject, 1_000_000)
		if err != nil {
			t.Fatal(err)
		}
		_, claims := verifyVAPID(t, h, keys.PublicKey)
		if claims["aud"] != aud || claims["exp"] != float64(1000+12*3600) {
			t.Errorf("%s: %v", endpoint, claims)
		}
	}
}

func TestTheLockScreenSaysNoMoreThanWhatHappened(t *testing.T) {
	n := map[string]any{"kind": "permission", "machine": "m 1", "sessionId": "s/1", "title": "x が権限の確認を待っています"}
	got, _ := json.Marshal(PayloadOf(n, "Bobert", 2))
	want := `{"title":"Bobert","body":"確認を待っています","kind":"permission","tag":"m 1/s/1","url":"/#/s/m%201/s%2F1","badge":2}`
	if string(got) != want {
		t.Errorf("%s", got)
	}
}

// apps/hub/test/push.test.ts:354 (4rtofl/Gasho.Legacy 3cbef57).
func TestTheLockScreenShowsAPluginsTitleAndGashosFixedWordsForTheOthers(t *testing.T) {
	n := map[string]any{"id": "1", "machine": "m", "sessionId": "s", "at": 1.0, "kind": "done", "title": "s の応答が終わりました", "body": "会話の中身", "read": false}
	if got := PayloadOf(n, "s", 0).Body; got != "応答が終わりました" {
		t.Errorf("%s", got)
	}
	n["title"] = "#5 のレビューが終わりました"
	n["plugin"] = "github-review"
	said := PayloadOf(n, "s", 0)
	if said.Body != "#5 のレビューが終わりました" || said.Kind != "done" {
		t.Errorf("%+v", said)
	}
}

func TestSubscriptionsAreChecked(t *testing.T) {
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	p256dh := b64.EncodeToString(ua.PublicKey().Bytes())
	authKey := b64.EncodeToString(bytes.Repeat([]byte{1}, 16))
	sub := func(endpoint string, keys map[string]any) map[string]any {
		return map[string]any{"endpoint": endpoint, "keys": keys}
	}
	good := map[string]any{"p256dh": p256dh, "auth": authKey}
	if _, _, _, ok := CheckSubscription(sub("https://push.example/x", good)); !ok {
		t.Error("a good one")
	}
	// The scheme in any case, as new URL() reads it.
	if _, _, _, ok := CheckSubscription(sub("HTTPS://push.example/x", good)); !ok {
		t.Error("HTTPS")
	}
	// Padded base64url is read as Buffer.from reads it.
	if _, _, _, ok := CheckSubscription(sub("https://push.example/x", map[string]any{"p256dh": p256dh + "=", "auth": authKey + "=="})); !ok {
		t.Error("padded")
	}
	for name, v := range map[string]any{
		"http":      sub("http://push.example/x", good),
		"not a URL": sub("not a url", good),
		"no //":     sub("https:x", good),
		"one /":     sub("https:/x", good),
		"backslash": sub(`https:\\x`, good),
		"too long":  sub("https://"+strings.Repeat("x", 1020), good),
		"auth":      sub("https://push.example/x", map[string]any{"p256dh": p256dh, "auth": "AAAA"}),
		"point":     sub("https://push.example/x", map[string]any{"p256dh": b64.EncodeToString(make([]byte, 65)), "auth": authKey}),
		"no keys":   map[string]any{"endpoint": "https://push.example/x"},
		"nil":       nil,
		"a string":  "https://push.example/x",
	} {
		if _, _, _, ok := CheckSubscription(v); ok {
			t.Errorf("%s taken", name)
		}
	}
	if got := CheckKinds([]any{"idle", "done", "x", 1.0}); !reflect.DeepEqual(got, []string{"done", "idle"}) {
		t.Errorf("%v", got)
	}
	if got := CheckKinds("done"); len(got) != 0 || got == nil {
		t.Errorf("%v", got)
	}
}

func device(t *testing.T, ctx context.Context, id string, revoked bool) {
	t.Helper()
	var at any
	if revoked {
		at = 1
	}
	if _, err := db.Exec(ctx, "INSERT INTO devices (id, kind, name, token_hash, created_at, last_seen_at, revoked_at) VALUES (?, 'browser', ?, ?, 0, 0, ?)", id, id, "h-"+id, at); err != nil {
		t.Fatal(err)
	}
}

func endpoints(subs []Subscription) []string {
	out := []string{}
	for _, s := range subs {
		out = append(out, s.DeviceID+" "+s.Endpoint)
	}
	return out
}

// push.test.ts:124 (4rtofl/Gasho.Legacy 3cbef57), what the database keeps.
func TestSubscriptionsAreKeptPerBrowserMovedWithTheirEndpointAndOnlyTheNewestFew(t *testing.T) {
	ctx := hubDB(t)
	device(t, ctx, "a", false)
	device(t, ctx, "b", false)
	device(t, ctx, "gone", true)
	p, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	ua, _ := ecdh.P256().GenerateKey(rand.Reader)
	keys := map[string]any{"p256dh": b64.EncodeToString(ua.PublicKey().Bytes()), "auth": b64.EncodeToString(make([]byte, 16))}
	subscribe := func(dev, endpoint string, kinds ...any) bool {
		t.Helper()
		ok, err := p.Subscribe(ctx, dev, map[string]any{"endpoint": endpoint, "keys": keys}, kinds)
		if err != nil {
			t.Fatal(err)
		}
		return ok
	}
	if !subscribe("a", "https://p.example/1", "done", "bogus", "permission") || subscribe("a", "http://p.example/1", "done") {
		t.Fatal("checked")
	}
	if subs, _ := SubscriptionsOf(ctx, "a"); len(subs) != 1 || !reflect.DeepEqual(subs[0].Kinds, []string{"done", "permission"}) {
		t.Errorf("%+v", subs)
	}
	// Another browser cannot drop it; the browser itself can; what is not a string drops nothing.
	_ = p.Unsubscribe(ctx, "b", "https://p.example/1")
	_ = p.Unsubscribe(ctx, "a", 42.0)
	if subs, _ := SubscriptionsOf(ctx, "a"); len(subs) != 1 {
		t.Errorf("%+v", subs)
	}
	// The same endpoint subscribed by another browser moves to it.
	subscribe("b", "https://p.example/1", "done")
	if subs, _ := Subscriptions(ctx); !reflect.DeepEqual(endpoints(subs), []string{"b https://p.example/1"}) {
		t.Errorf("%v", endpoints(subs))
	}
	_ = p.Unsubscribe(ctx, "b", "https://p.example/1")
	// Only the newest few per browser: created_at, then endpoint, orders them.
	for i := range 7 {
		subscribe("a", "https://p.example/n"+string(rune('0'+i)), "done")
	}
	subs, _ := SubscriptionsOf(ctx, "a")
	if len(subs) != maxPerDevice {
		t.Errorf("%v", endpoints(subs))
	}
	// A revoked browser's subscription, left by an older Gasho server, is not sent to.
	if _, err := db.Exec(ctx, "INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES ('https://p.example/old', 'gone', 'p', 'a', '[\"done\"]', 0)"); err != nil {
		t.Fatal(err)
	}
	all, _ := Subscriptions(ctx)
	for _, s := range all {
		if s.DeviceID == "gone" {
			t.Error("a revoked browser's")
		}
	}
	if len(all) != maxPerDevice {
		t.Errorf("%v", endpoints(all))
	}
}
