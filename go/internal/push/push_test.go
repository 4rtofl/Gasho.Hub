// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/json"
	"path/filepath"
	"testing"

	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
)

// hubDB is the context of an application on a new, migrated hub.db.
func hubDB(t *testing.T) context.Context {
	t.Helper()
	a, err := app.New(filepath.Join(t.TempDir(), "hub.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { a.Close() })
	if _, err := app.Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	return a.Context(context.Background())
}

func TestAJWKOfNodeIsRead(t *testing.T) {
	// As node:crypto exports a P-256 private key: its keys in another order.
	secret, _ := ecdh.P256().GenerateKey(rand.Reader)
	var k map[string]string
	_ = json.Unmarshal([]byte(ToJWK(secret)), &k)
	node, _ := json.Marshal(map[string]string{"kty": "EC", "x": k["x"], "y": k["y"], "crv": "P-256", "d": k["d"]})
	read, err := FromJWK(string(node))
	if err != nil {
		t.Fatal(err)
	}
	if keysOf(read).PublicKey != keysOf(secret).PublicKey {
		t.Error("another key")
	}
	if p, _ := b64.DecodeString(keysOf(secret).PublicKey); len(p) != 65 || p[0] != 4 {
		t.Errorf("public key %d bytes", len(p))
	}
	// x and y of another key.
	other, _ := ecdh.P256().GenerateKey(rand.Reader)
	var o map[string]string
	_ = json.Unmarshal([]byte(ToJWK(other)), &o)
	k["x"] = o["x"]
	wrong, _ := json.Marshal(k)
	if _, err := FromJWK(string(wrong)); err == nil {
		t.Error("x of another key")
	}
}

func TestTheVAPIDKeysAreMadeOnceAndKept(t *testing.T) {
	ctx := hubDB(t)
	first, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	again, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	if first.Keys().PublicKey != again.Keys().PublicKey || first.Keys().PublicKey == "" {
		t.Error("made again")
	}
	saved, ok, err := getMeta(ctx, "vapid")
	if err != nil || !ok {
		t.Fatal(ok, err)
	}
	var k map[string]string
	if err := json.Unmarshal([]byte(saved), &k); err != nil || k["kty"] != "EC" || k["crv"] != "P-256" || k["d"] == "" {
		t.Errorf("%s", saved)
	}
	// A key that cannot be read is made again.
	if err := setMeta(ctx, "vapid", "nope"); err != nil {
		t.Fatal(err)
	}
	remade, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	if remade.Keys().PublicKey == first.Keys().PublicKey {
		t.Error("not made again")
	}
	if s, _, _ := getMeta(ctx, "vapid"); s == "nope" {
		t.Error("not kept")
	}
}

func TestABrowserIsToldThePublicKeyAndItsSubscriptions(t *testing.T) {
	ctx := hubDB(t)
	p, err := New(ctx, DefaultVAPIDSubject)
	if err != nil {
		t.Fatal(err)
	}
	info, err := p.Info(ctx, "d1")
	if err != nil {
		t.Fatal(err)
	}
	if want := `{"publicKey":"` + p.Keys().PublicKey + `","subscriptions":[]}`; string(info) != want {
		t.Errorf("%s", info)
	}
	for _, row := range [][]any{
		{"https://push.example/b", "d1", `["done","idle"]`, 2},
		{"https://push.example/a", "d1", `nope`, 1},
		{"https://push.example/c", "d2", `["error"]`, 0},
	} {
		if _, err := db.Exec(ctx, "INSERT INTO push_subscriptions (endpoint, device_id, p256dh, auth, kinds, created_at) VALUES (?, ?, 'p', 'a', ?, ?)", row...); err != nil {
			t.Fatal(err)
		}
	}
	info, err = p.Info(ctx, "d1")
	if err != nil {
		t.Fatal(err)
	}
	want := `{"publicKey":"` + p.Keys().PublicKey + `","subscriptions":[{"endpoint":"https://push.example/a","kinds":[]},{"endpoint":"https://push.example/b","kinds":["done","idle"]}]}`
	if string(info) != want {
		t.Errorf("%s", info)
	}
}
