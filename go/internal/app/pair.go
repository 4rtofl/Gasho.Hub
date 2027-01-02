// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"strings"
	"time"
	"unicode"
	"unicode/utf16"

	"go.laravel.com/console"
	"go.laravel.com/web"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

const (
	maxName = 60
	maxBody = 64 * 1024
	badKind = "kind must be browser, machine or senju"
)

// newPairLimiter slows down guessing pairing codes: 10 wrong ones in 10 minutes from one address. Each application has
// its own (api), so the wrong codes a test sends do not count for the tests after it.
func newPairLimiter() *auth.RateLimiter { return auth.NewRateLimiter(10, 10*60_000) }

// pair is POST /api/pair (server.ts of the TypeScript gasho-hub, web.rs of the Rust one): a browser or a working server
// registers with a pairing code. A working server and a Senju get their token in the answer; a browser gets it as its
// cookie. A code issued for another kind is answered as a wrong one, and may still be used for its own.
//
// The cookie is Secure when the request came over HTTPS, as Laravel Go's kernel reads it of a proxy
// (X-Forwarded-Proto; every proxy is trusted: Options). The limit on wrong codes is by the socket's address, whatever
// X-Forwarded-For says.
func pair(r *web.Request, limiter *auth.RateLimiter) *web.Response {
	if r.Method != http.MethodPost {
		return notFound(r)
	}
	if res := checkSameOrigin(r); res != nil {
		return res
	}
	ip := peer(r)
	if limiter.Blocked(ip, auth.NowMs()) {
		hublog.Refused(r.RemoteAddr, "a registration", "too many wrong codes")
		return Error(http.StatusTooManyRequests, "too many attempts; wait a few minutes")
	}
	body, res := readJSON(r)
	if res != nil {
		return res
	}
	fields, res := object(body)
	if res != nil {
		return res
	}
	kindName, _ := jsonString(fields["kind"])
	kind, ok := store.ParseKind(kindName)
	if !ok {
		return Error(http.StatusBadRequest, badKind)
	}
	name, res := cleanName(fields["name"])
	if res != nil {
		return res
	}
	consumed := false
	if code, ok := jsonString(fields["code"]); ok {
		var err error
		if consumed, err = store.ConsumePairingCode(r.Context(), code, kind, auth.NowMs()); err != nil {
			return internalError(err)
		}
	}
	if !consumed {
		limiter.Fail(ip, auth.NowMs())
		// Not the code, nor the name, in whose place it may have been typed.
		hublog.Warnf("refused a registration from %s: the code is wrong, used or expired (for a %s)", ip, kind)
		return Error(http.StatusBadRequest, "the code is wrong, used or expired")
	}
	device, token, err := store.CreateDevice(r.Context(), kind, name, auth.NowMs())
	if err != nil {
		return internalError(err)
	}
	// A Senju connects with its token as a working server does.
	if kind == store.Machine || kind == store.Senju {
		return JSON(http.StatusCreated, struct {
			DeviceID string `json:"deviceId"`
			Name     string `json:"name"`
			Token    string `json:"token"`
		}{device.ID, device.Name, token})
	}
	return JSON(http.StatusCreated, struct {
		DeviceID string `json:"deviceId"`
		Name     string `json:"name"`
	}{device.ID, device.Name}).WithHeader("Set-Cookie", auth.Cookie(device.ID, token, r.IsSecure()))
}

func internalError(err error) *web.Response {
	logError("api error %v", err)
	return Error(http.StatusInternalServerError, "internal error")
}

// checkSameOrigin blocks requests from other sites: a change must be JSON (which forms cannot send), from the same
// origin or one allowed (gasho-web's: AllowOrigins).
func checkSameOrigin(r *web.Request) *web.Response {
	if origin := r.Header.Get("Origin"); origin != "" {
		if _, ok := ws.URLHost(origin); !ok {
			return Error(http.StatusForbidden, "bad origin")
		}
		if !allowed.Permits(origin, r.Host) {
			return Error(http.StatusForbidden, "cross-origin request")
		}
	}
	if r.Method != http.MethodGet && !strings.HasPrefix(r.Header.Get("Content-Type"), "application/json") {
		return Error(http.StatusUnsupportedMediaType, "send application/json")
	}
	return nil
}

// peer is the address the request came from: the socket's, not X-Forwarded-For's (web.Request.IP), which anyone
// may write when every proxy is trusted.
func peer(r *web.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil {
		return "unknown"
	}
	if ip := net.ParseIP(host); ip != nil {
		if v4 := ip.To4(); v4 != nil {
			return v4.String()
		}
		return ip.String()
	}
	return host
}

// readJSON reads the body as JSON: {} when empty.
func readJSON(r *web.Request) (json.RawMessage, *web.Response) { return readJSONUpTo(r, maxBody) }

// readJSONUpTo is readJSON of a body of at most max bytes.
func readJSONUpTo(r *web.Request, max int) (json.RawMessage, *web.Response) {
	data, err := io.ReadAll(io.LimitReader(r.Body, int64(max)+1))
	if err != nil || len(data) > max {
		return nil, Error(http.StatusRequestEntityTooLarge, "request too large")
	}
	if len(data) == 0 {
		return json.RawMessage("{}"), nil
	}
	if !json.Valid(data) {
		return nil, Error(http.StatusBadRequest, "invalid JSON")
	}
	return data, nil
}

// object is the properties of a body as JavaScript reads them: null has none to read (a TypeError, answered with
// 500); anything else but an object has none.
func object(body json.RawMessage) (map[string]json.RawMessage, *web.Response) {
	if strings.TrimSpace(string(body)) == "null" {
		return nil, Error(http.StatusInternalServerError, "internal error")
	}
	var fields map[string]json.RawMessage
	_ = json.Unmarshal(body, &fields)
	return fields, nil
}

func jsonString(v json.RawMessage) (string, bool) {
	if len(v) == 0 || v[0] != '"' {
		return "", false
	}
	var s string
	return s, json.Unmarshal(v, &s) == nil
}

// cleanName is a device's name: trimmed, its runs of white space made one space, 1 to 60 characters (as JavaScript
// counts them).
func cleanName(v json.RawMessage) (string, *web.Response) {
	s, _ := jsonString(v)
	name := strings.Join(strings.FieldsFunc(s, unicode.IsSpace), " ")
	if n := len(utf16.Encode([]rune(name))); n == 0 || n > maxName {
		return "", Error(http.StatusBadRequest, fmt.Sprintf("name must be 1-%d characters", maxName))
	}
	return name, nil
}

// Pair is `pair`: it issues a registration code (valid for 10 minutes, single use), with --kind for a device of that
// kind only.
type Pair struct{ kind store.Kind }

func (*Pair) Name() string { return "pair" }
func (*Pair) Description() string {
	return "Issue a registration code (valid for 10 minutes, single use)"
}

func (p *Pair) Flags(flags *flag.FlagSet) {
	flags.Func("kind", "Issue a code that registers this `kind` only: browser, machine or senju", func(s string) error {
		kind, ok := store.ParseKind(s)
		if !ok {
			return errors.New(badKind)
		}
		p.kind = kind
		return nil
	})
}

// where is, by kind, the line of `pair` that says where its code goes. `pair` with no --kind prints the first two, as
// it did before there were kinds.
var where = []struct {
	kind store.Kind
	line string
}{
	{store.Browser, "- app: open Gasho Canary, and enter http://<this server>:7742 and the code"},
	{store.Machine, "- working server: curl -fsSL https://gasho.4rtofl.org/daemon/install.sh | sh -s -- --server http://<this server>:7742 --code <code>"},
	{store.Senju, "- Senju: gasho-senju register --server http://<this server>:7742 --code <code>"},
}

// Run prints the code in a line `registration code: <code>`, which Gasho.Installer reads: its form stays.
func (p *Pair) Run(ctx context.Context, c *console.Console) error {
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		return err
	}
	code, err := store.CreatePairingCode(ctx, p.kind, "cli", auth.NowMs())
	if err != nil {
		return err
	}
	out := fmt.Sprintf("registration code: %s\nvalid until %s (single use)\n", code.Code, LocalTime(code.ExpiresAt))
	for _, w := range where {
		if w.kind == p.kind || p.kind == "" && w.kind != store.Senju {
			out += w.line + "\n"
		}
	}
	_, err = fmt.Fprint(c.Stdout(), out)
	return err
}

// LocalTime is a time as Date.prototype.toLocaleString() writes it in en-US: "12/3/2026, 3:04:05 PM".
func LocalTime(ms int64) string {
	return time.UnixMilli(ms).Local().Format("1/2/2006, 3:04:05 PM")
}
