// SPDX-FileCopyrightText: 2027 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"encoding/json"
	"net/http"
	"strings"

	"go.laravel.com/web"

	"github.com/4rtofl/Gasho.Hub/go/internal/handover"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// maxHandover is the most bytes of a handover: the names and the headings of every worktree the person ever named.
const maxHandover = 8 << 20

// machine is the registered gasho-daemon asking (Authorization: Bearer <machine id>.<token>, the id and token of its
// hello), or the answer to give when it is not one (401).
func machine(r *web.Request) (*store.Device, *web.Response) {
	refused := func() (*store.Device, *web.Response) {
		hublog.Refused(r.RemoteAddr, "a handover", "this working server is not registered")
		return nil, Error(http.StatusUnauthorized, "this working server is not registered")
	}
	credentials, ok := strings.CutPrefix(r.Header.Get("Authorization"), "Bearer ")
	if !ok {
		return refused()
	}
	id, token, ok := strings.Cut(credentials, ".")
	if !ok || id == "" || token == "" {
		return refused()
	}
	d, err := store.VerifyDevice(r.Context(), id, token, store.Machine)
	if err != nil {
		return nil, internalError(err)
	}
	if d == nil {
		return refused()
	}
	return d, nil
}

// handOver is POST /api/handover: a gasho-daemon that was used without a Gasho server, registered now, hands over what
// the person set there (package handover, docs/direct-handover.md). Once it is answered, all of it is kept; else
// nothing of it is, and it may be handed over again.
func handOver(r *web.Request) *web.Response {
	if r.Method != http.MethodPost {
		return notFound(r)
	}
	if res := checkSameOrigin(r); res != nil {
		return res
	}
	d, res := machine(r)
	if res != nil {
		return res
	}
	body, res := readJSONUpTo(r, maxHandover)
	if res != nil {
		return res
	}
	var record handover.Record
	if err := json.Unmarshal(body, &record); err != nil {
		return Error(http.StatusBadRequest, "the handover is not as expected")
	}
	if err := handover.Take(r.Context(), d.ID, record); err != nil {
		return internalError(err)
	}
	hublog.Logf("%s: took the headings and the settings of when it had no Gasho server", d.Name)
	if deviceEvents.HandedOver != nil {
		deviceEvents.HandedOver(d.ID)
	}
	return JSON(http.StatusOK, done{true})
}
