// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package push is Web Push to the browsers that asked for it: push.ts of the TypeScript gasho-hub (4rtofl/Gasho.Legacy
// 3cbef57) and src/push.rs of the Rust one. The VAPID keys (RFC 8292) are kept in hub.db's meta as the TypeScript
// gasho-hub keeps them (a JWK of the P-256 private key, under "vapid"), and the browsers' subscriptions in
// push_subscriptions. Each function works on the database of ctx (the application's, through Laravel Go's db
// package).
//
// What a browser is told (snapshot.push, push: Info) is here; subscribing and unsubscribing (push.subscribe,
// push.unsubscribe), the encryption of a message (RFC 8291) and its sending (Notify) are in send.go.
package push

import (
	"context"
	"crypto/ecdh"
	"crypto/rand"
	"encoding/base64"
	"encoding/json"
	"errors"
	"os"

	"go.laravel.com/db"
)

// DefaultVAPIDSubject is who sends, as the push services see it (VAPID sub): a URL of the project, no personal
// contact.
const DefaultVAPIDSubject = "https://github.com/4rtofl/Gasho"

// NotificationKinds is the kinds of notification a subscription may ask for.
var NotificationKinds = []string{"done", "permission", "idle", "error"}

// vapidKey is the key of the VAPID keys in meta.
const vapidKey = "vapid"

var b64 = base64.RawURLEncoding

// SubjectFromEnv is GASHO_VAPID_SUBJECT, or DefaultVAPIDSubject when it is unset or empty (src/serve.rs).
func SubjectFromEnv() string {
	if s := os.Getenv("GASHO_VAPID_SUBJECT"); s != "" {
		return s
	}
	return DefaultVAPIDSubject
}

// Keys is the VAPID keys.
type Keys struct {
	// Secret is the P-256 private key.
	Secret *ecdh.PrivateKey
	// PublicKey is the uncompressed P-256 point (65 bytes), base64url: browsers subscribe with it.
	PublicKey string
}

func keysOf(secret *ecdh.PrivateKey) Keys {
	return Keys{Secret: secret, PublicKey: b64.EncodeToString(secret.PublicKey().Bytes())}
}

// jwk is a P-256 private key as a JWK (RFC 7517), as the Rust gasho-hub writes it and node:crypto exports it.
type jwk struct {
	Kty string `json:"kty"`
	Crv string `json:"crv"`
	X   string `json:"x"`
	Y   string `json:"y"`
	D   string `json:"d"`
}

// ToJWK writes a private key as a JWK.
func ToJWK(secret *ecdh.PrivateKey) string {
	pub := secret.PublicKey().Bytes() // 0x04 || x || y
	b, _ := json.Marshal(jwk{
		Kty: "EC", Crv: "P-256",
		X: b64.EncodeToString(pub[1:33]), Y: b64.EncodeToString(pub[33:65]),
		D: b64.EncodeToString(secret.Bytes()),
	})
	return string(b)
}

// FromJWK reads a private key from a JWK: of the curve P-256, with x and y those of d.
func FromJWK(s string) (*ecdh.PrivateKey, error) {
	var k jwk
	if err := json.Unmarshal([]byte(s), &k); err != nil {
		return nil, err
	}
	if k.Kty != "EC" || k.Crv != "P-256" {
		return nil, errors.New("not a P-256 key")
	}
	d, err := b64.DecodeString(k.D)
	if err != nil || len(d) != 32 {
		return nil, errors.New("a bad d")
	}
	secret, err := ecdh.P256().NewPrivateKey(d)
	if err != nil {
		return nil, err
	}
	x, errX := b64.DecodeString(k.X)
	y, errY := b64.DecodeString(k.Y)
	pub := secret.PublicKey().Bytes()
	if errX != nil || errY != nil || string(x) != string(pub[1:33]) || string(y) != string(pub[33:65]) {
		return nil, errors.New("x and y are not those of d")
	}
	return secret, nil
}

func getMeta(ctx context.Context, key string) (string, bool, error) {
	values, err := db.Select[string](ctx, "SELECT value FROM meta WHERE key = ?", key)
	if err != nil || len(values) == 0 {
		return "", false, err
	}
	return values[0], true, nil
}

func setMeta(ctx context.Context, key, value string) error {
	_, err := db.Exec(ctx, "INSERT INTO meta (key, value) VALUES (?, ?) ON CONFLICT(key) DO UPDATE SET value = excluded.value", key, value)
	return err
}

// VAPIDKeys is the VAPID keys in the database, made and kept the first time. A key that cannot be read is made again:
// the subscriptions made with the old one stop working, and the browsers subscribe again.
func VAPIDKeys(ctx context.Context) (Keys, error) {
	saved, ok, err := getMeta(ctx, vapidKey)
	if err != nil {
		return Keys{}, err
	}
	if ok {
		if secret, err := FromJWK(saved); err == nil {
			return keysOf(secret), nil
		}
	}
	secret, err := ecdh.P256().GenerateKey(rand.Reader)
	if err != nil {
		return Keys{}, err
	}
	if err := setMeta(ctx, vapidKey, ToJWK(secret)); err != nil {
		return Keys{}, err
	}
	return keysOf(secret), nil
}

// Subscription is a browser's Web Push subscription, as kept.
type Subscription struct {
	Endpoint string
	DeviceID string
	P256dh   string
	Auth     string
	Kinds    []string
}

type subscriptionRow struct {
	Endpoint string `db:"endpoint"`
	DeviceID string `db:"device_id"`
	P256dh   string `db:"p256dh"`
	Auth     string `db:"auth"`
	Kinds    string `db:"kinds"`
}

func (r subscriptionRow) subscription() Subscription {
	var kinds []string
	// Kinds that cannot be read are none.
	if json.Unmarshal([]byte(r.Kinds), &kinds) != nil || kinds == nil {
		kinds = []string{}
	}
	return Subscription{Endpoint: r.Endpoint, DeviceID: r.DeviceID, P256dh: r.P256dh, Auth: r.Auth, Kinds: kinds}
}

// SubscriptionsOf is a browser's subscriptions, oldest first.
func SubscriptionsOf(ctx context.Context, deviceID string) ([]Subscription, error) {
	rows, err := db.Select[subscriptionRow](ctx,
		"SELECT endpoint, device_id, p256dh, auth, kinds FROM push_subscriptions WHERE device_id = ? ORDER BY created_at, endpoint", deviceID)
	if err != nil {
		return nil, err
	}
	out := make([]Subscription, len(rows))
	for i, r := range rows {
		out[i] = r.subscription()
	}
	return out, nil
}

// Push is Web Push with the VAPID keys of the database.
type Push struct {
	keys Keys
	// Subject is who sends (VAPID sub).
	Subject string
}

// New reads the VAPID keys of the database of ctx (made the first time).
func New(ctx context.Context, subject string) (*Push, error) {
	keys, err := VAPIDKeys(ctx)
	if err != nil {
		return nil, err
	}
	return &Push{keys: keys, Subject: subject}, nil
}

// Keys is the VAPID keys.
func (p *Push) Keys() Keys { return p.keys }

// InfoSubscription is a subscription as its browser is told of it.
type InfoSubscription struct {
	Endpoint string   `json:"endpoint"`
	Kinds    []string `json:"kinds"`
}

// Info is what a browser is told (snapshot.push): the public key, and its subscriptions.
type Info struct {
	PublicKey     string             `json:"publicKey"`
	Subscriptions []InfoSubscription `json:"subscriptions"`
}

// Info is what the browser deviceID is told, in JSON: snapshot.push.
func (p *Push) Info(ctx context.Context, deviceID string) (json.RawMessage, error) {
	subs, err := SubscriptionsOf(ctx, deviceID)
	if err != nil {
		return nil, err
	}
	info := Info{PublicKey: p.keys.PublicKey, Subscriptions: make([]InfoSubscription, len(subs))}
	for i, s := range subs {
		info.Subscriptions[i] = InfoSubscription{Endpoint: s.Endpoint, Kinds: s.Kinds}
	}
	return json.Marshal(info)
}
