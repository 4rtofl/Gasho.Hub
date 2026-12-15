// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"encoding/json"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// A registered browser lists the devices, renames one and revokes one; the relay hears of both; revoking itself takes
// its cookie away. Without its cookie, it is told it is not registered.
func TestTheDevicesAPI(t *testing.T) {
	h, ctx := pairApp(t)
	var revoked, renamed []string
	OnDevices(DeviceEvents{
		Revoked: func(id string) { revoked = append(revoked, id) },
		Renamed: func(id, name string) { renamed = append(renamed, id+" "+name) },
	})
	t.Cleanup(func() { OnDevices(DeviceEvents{}) })
	me, token, err := store.CreateDevice(ctx, store.Browser, "iPhone", 1)
	if err != nil {
		t.Fatal(err)
	}
	machine, _, err := store.CreateDevice(ctx, store.Machine, "ubuntu", 2)
	if err != nil {
		t.Fatal(err)
	}
	cookie := auth.DeviceCookie + "=" + me.ID + "." + token
	call := func(method, path, body string, withCookie bool) *httptest.ResponseRecorder {
		r := httptest.NewRequest(method, "http://127.0.0.1:7740"+path, strings.NewReader(body))
		r.RemoteAddr = "127.0.0.1:5000"
		r.Header.Set("Content-Type", "application/json")
		if withCookie {
			r.Header.Set("Cookie", cookie)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, r)
		return w
	}

	if w := call("GET", "/api/devices", "", false); w.Code != 401 || !strings.Contains(w.Body.String(), "this browser is not registered") {
		t.Fatalf("without the cookie: %d %s", w.Code, w.Body)
	}
	w := call("GET", "/api/devices", "", true)
	var list []map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &list); err != nil || w.Code != 200 || len(list) != 2 || list[0]["current"] != true || list[1]["current"] != false || list[1]["kind"] != "machine" {
		t.Fatalf("list: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/me", "", true); w.Code != 200 || !strings.Contains(w.Body.String(), `"current":true`) {
		t.Fatalf("me: %d %s", w.Code, w.Body)
	}
	if w := call("PATCH", "/api/devices/"+machine.ID, `{"name":"  build   box "}`, true); w.Code != 200 || len(renamed) != 1 || renamed[0] != machine.ID+" build box" {
		t.Fatalf("rename: %d %s %v", w.Code, w.Body, renamed)
	}
	if w := call("DELETE", "/api/devices/"+machine.ID, "", true); w.Code != 200 || w.Header().Get("Set-Cookie") != "" || len(revoked) != 1 {
		t.Fatalf("revoke: %d %s %v", w.Code, w.Body, revoked)
	}
	if w := call("DELETE", "/api/devices/"+machine.ID, "", true); w.Code != 404 || !strings.Contains(w.Body.String(), "no such device") {
		t.Fatalf("revoke again: %d %s", w.Code, w.Body)
	}
	if w := call("GET", "/api/devices/"+machine.ID, "", true); w.Code != 404 {
		t.Fatalf("GET of a device: %d", w.Code)
	}
	if w := call("DELETE", "/api/devices/"+me.ID, "", true); w.Code != 200 || w.Header().Get("Set-Cookie") != auth.ClearCookie() {
		t.Fatalf("revoke itself: %d %q", w.Code, w.Header().Get("Set-Cookie"))
	}
	if w := call("GET", "/api/me", "", true); w.Code != 401 {
		t.Fatalf("after revoking itself: %d", w.Code)
	}
}
