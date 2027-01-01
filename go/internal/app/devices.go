// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"fmt"
	"net/http"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/web"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// DeviceEvents is how the relay hears of a device revoked or renamed through the API, to close its connections or
// rename the working server (DeviceChange of the Rust gasho-hub), and of a working server that handed over what was set
// on it (handOver). serve sets it as it starts the relay.
type DeviceEvents struct {
	Revoked    func(id string)
	Renamed    func(id, name string)
	HandedOver func(id string)
}

var deviceEvents DeviceEvents

// OnDevices sets who hears of devices revoked or renamed through the API.
func OnDevices(e DeviceEvents) { deviceEvents = e }

type done struct {
	OK bool `json:"ok"`
}

// listed is a device as the API shows it (DeviceInfo of the protocol), and whether it is the browser asking.
type listed struct {
	ID         string     `json:"id"`
	Kind       store.Kind `json:"kind"`
	Name       string     `json:"name"`
	CreatedAt  int64      `json:"createdAt"`
	LastSeenAt *int64     `json:"lastSeenAt,omitempty"`
	Current    bool       `json:"current"`
}

// browser is the registered browser asking, or the answer to give when it is not one (401).
func browser(r *web.Request) (*store.Device, *web.Response) {
	id, token, ok := auth.ParseDeviceCookie(r.Header.Get("Cookie"))
	if !ok {
		return nil, notRegistered(r)
	}
	d, err := store.VerifyDevice(r.Context(), id, token, store.Browser)
	if err != nil {
		return nil, internalError(err)
	}
	if d == nil {
		return nil, notRegistered(r)
	}
	return d, nil
}

func notRegistered(r *web.Request) *web.Response {
	hublog.Refused(r.RemoteAddr, "a request to the API", "this browser is not registered")
	return Error(http.StatusUnauthorized, "this browser is not registered")
}

// me is GET /api/me: the browser asking.
func me(r *web.Request) *web.Response {
	if r.Method != http.MethodGet {
		return notFound(r)
	}
	d, res := browser(r)
	if res != nil {
		return res
	}
	return JSON(http.StatusOK, listed{ID: d.ID, Kind: d.Kind, Name: d.Name, CreatedAt: d.CreatedAt, Current: true})
}

// logout is POST /api/logout: the browser asking revokes itself and loses its cookie.
func logout(r *web.Request) *web.Response {
	if r.Method != http.MethodPost {
		return notFound(r)
	}
	if res := checkSameOrigin(r); res != nil {
		return res
	}
	d, res := browser(r)
	if res != nil {
		return res
	}
	if _, err := revokeDevice(r, d.ID); err != nil {
		return internalError(err)
	}
	return JSON(http.StatusOK, done{true}).WithHeader("Set-Cookie", auth.ClearCookie())
}

// devices is GET /api/devices: the devices not revoked, oldest first.
func devices(r *web.Request) *web.Response {
	if r.Method != http.MethodGet {
		return notFound(r)
	}
	d, res := browser(r)
	if res != nil {
		return res
	}
	list, err := store.ListDevices(r.Context())
	if err != nil {
		return internalError(err)
	}
	out := make([]listed, len(list))
	for i, x := range list {
		out[i] = listed{ID: x.ID, Kind: x.Kind, Name: x.Name, CreatedAt: x.CreatedAt, LastSeenAt: x.LastSeenAt, Current: x.ID == d.ID}
	}
	return JSON(http.StatusOK, out)
}

// pairingCodes is POST /api/pairing-codes: a registered browser issues a pairing code for another device, of the kind
// asked for (kind), or of any when none is (docs/compatibility.md); the answer then has no kind, as before there were
// any.
func pairingCodes(r *web.Request) *web.Response {
	if r.Method != http.MethodPost {
		return notFound(r)
	}
	if res := checkSameOrigin(r); res != nil {
		return res
	}
	d, res := browser(r)
	if res != nil {
		return res
	}
	body, res := readJSON(r)
	if res != nil {
		return res
	}
	// A body with no properties (null included) asks for no kind.
	fields, _ := object(body)
	var kind store.Kind
	if v := fields["kind"]; len(v) > 0 && string(v) != "null" {
		name, _ := jsonString(v)
		var ok bool
		if kind, ok = store.ParseKind(name); !ok {
			return Error(http.StatusBadRequest, badKind)
		}
	}
	code, err := store.CreatePairingCode(r.Context(), kind, store.ByDevice(d.ID), auth.NowMs())
	if err != nil {
		return internalError(err)
	}
	return JSON(http.StatusCreated, struct {
		Code      string     `json:"code"`
		ExpiresAt int64      `json:"expiresAt"`
		Kind      store.Kind `json:"kind,omitempty"`
	}{code.Code, code.ExpiresAt, kind})
}

// isDeviceID is a device id as the TypeScript gasho-hub's route takes it: 36 of 0-9, a-f and "-".
func isDeviceID(id string) bool {
	if len(id) != 36 {
		return false
	}
	for _, c := range id {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c == '-') {
			return false
		}
	}
	return true
}

// device is DELETE (revoke) and PATCH (rename) of /api/devices/{id}.
func device(r *web.Request) *web.Response {
	id := strings.TrimPrefix(r.URL.Path, "/api/devices/")
	if !isDeviceID(id) || r.Method != http.MethodPatch && r.Method != http.MethodDelete {
		return notFound(r)
	}
	if res := checkSameOrigin(r); res != nil {
		return res
	}
	me, res := browser(r)
	if res != nil {
		return res
	}
	if r.Method == http.MethodDelete {
		revoked, err := revokeDevice(r, id)
		if err != nil {
			return internalError(err)
		}
		if !revoked {
			return Error(http.StatusNotFound, "no such device")
		}
		answer := JSON(http.StatusOK, done{true})
		if id == me.ID {
			answer = answer.WithHeader("Set-Cookie", auth.ClearCookie())
		}
		return answer
	}
	body, res := readJSON(r)
	if res != nil {
		return res
	}
	fields, res := object(body)
	if res != nil {
		return res
	}
	name, res := cleanName(fields["name"])
	if res != nil {
		return res
	}
	renamed, err := store.RenameDevice(r.Context(), id, name)
	if err != nil {
		return internalError(err)
	}
	if !renamed {
		return Error(http.StatusNotFound, "no such device")
	}
	if deviceEvents.Renamed != nil {
		deviceEvents.Renamed(id, name)
	}
	return JSON(http.StatusOK, done{true})
}

// revokeDevice revokes a device, and has the relay close its connections.
func revokeDevice(r *web.Request, id string) (bool, error) {
	revoked, err := store.RevokeDevice(r.Context(), id, auth.NowMs())
	if err != nil || !revoked {
		return false, err
	}
	if deviceEvents.Revoked != nil {
		deviceEvents.Revoked(id)
	}
	return true, nil
}

// Devices is `devices`: the devices not revoked.
type Devices struct{}

func (*Devices) Name() string        { return "devices" }
func (*Devices) Description() string { return "List registered browsers and working servers" }

func (*Devices) Run(ctx context.Context, c *console.Console) error {
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		return err
	}
	list, err := store.ListDevices(ctx)
	if err != nil {
		return err
	}
	for _, d := range list {
		seen := "never"
		if d.LastSeenAt != nil {
			seen = LocalTime(*d.LastSeenAt)
		}
		if _, err := fmt.Fprintf(c.Stdout(), "%s  %-7s  %s  (last seen: %s)\n", d.ID, d.Kind, d.Name, seen); err != nil {
			return err
		}
	}
	return nil
}

// Revoke is `revoke <id>`: a running Gasho server notices within 30 s and disconnects it.
type Revoke struct{}

func (*Revoke) Name() string { return "revoke" }
func (*Revoke) Description() string {
	return "Revoke a registration (the server disconnects it within 30 s)"
}
func (*Revoke) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "ID", Description: "The device to revoke", Required: true}}
}

func (*Revoke) Run(ctx context.Context, c *console.Console) error {
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		return err
	}
	id := c.Args[0]
	revoked, err := store.RevokeDevice(ctx, id, auth.NowMs())
	if err != nil {
		return err
	}
	if revoked {
		_, err = fmt.Fprintf(c.Stdout(), "revoked %s\n", id)
	} else {
		_, err = fmt.Fprintf(c.Stdout(), "no active device %s\n", id)
	}
	return err
}
