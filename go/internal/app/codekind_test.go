// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

package app

import (
	"bytes"
	"cmp"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/console"
	"go.laravel.com/db"

	"github.com/4rtofl/Gasho.Hub/go/internal/auth"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/store"
)

// The kinds of registration codes (4rtofl/Gasho.Hub#353), through what gives and takes them: POST /api/pairing-codes,
// POST /api/pair, the devices' API and the commands.

var kinds = []string{"browser", "machine", "senju"}

const refused = "the code is wrong, used or expired"

// request is a request of a registered browser (its cookie), or of no one yet (none).
func request(h http.Handler, method, path, body, cookie string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "http://127.0.0.1:7740"+path, strings.NewReader(body))
	r.RemoteAddr = "192.0.2.7:50000"
	r.Header.Set("Content-Type", "application/json")
	if cookie != "" {
		r.Header.Set("Cookie", cookie)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, r)
	return w
}

// registered is a browser registered already: its id and its cookie.
func registered(t *testing.T, ctx context.Context, name string) (id, cookie string) {
	t.Helper()
	d, token, err := store.CreateDevice(ctx, store.Browser, name, auth.NowMs())
	if err != nil {
		t.Fatal(err)
	}
	return d.ID, auth.DeviceCookie + "=" + d.ID + "." + token
}

// issue is POST /api/pairing-codes, which must give a code: the code, and the whole answer.
func issue(t *testing.T, h http.Handler, cookie, body string) (string, map[string]any) {
	t.Helper()
	w := request(h, "POST", "/api/pairing-codes", body, cookie)
	var answer map[string]any
	if err := json.Unmarshal(w.Body.Bytes(), &answer); err != nil || w.Code != 201 {
		t.Fatalf("POST /api/pairing-codes %s: %d %s", body, w.Code, w.Body)
	}
	code, _ := answer["code"].(string)
	return code, answer
}

// register is POST /api/pair with the code, as a device of the kind.
func register(h http.Handler, code, kind string) *httptest.ResponseRecorder {
	return request(h, "POST", "/api/pair", fmt.Sprintf(`{"code":%q,"kind":%q,"name":"x"}`, code, kind), "")
}

func takes(t *testing.T, h http.Handler, code, kind string) {
	t.Helper()
	if w := register(h, code, kind); w.Code != 201 {
		t.Errorf("a %s with the code: %d %s", kind, w.Code, w.Body)
	}
}

func refuses(t *testing.T, h http.Handler, code, kind string) {
	t.Helper()
	w := register(h, code, kind)
	if w.Code != 400 || !strings.Contains(w.Body.String(), refused) || w.Header().Get("Set-Cookie") != "" {
		t.Errorf("a %s with a code it cannot use: %d %s", kind, w.Code, w.Body)
	}
}

// command runs a command of gasho-hub on the application, and gives what it printed.
func command(a *laravel.App, args ...string) (string, error) {
	var out, errs bytes.Buffer
	err := a.Call(context.Background(), console.New(strings.NewReader(""), &out, &errs), args...)
	return out.String(), err
}

func app(t *testing.T) (*laravel.App, context.Context) {
	t.Helper()
	h, ctx := pairApp(t)
	return h.(*laravel.App), ctx
}

// A code issued for a kind registers a device of that kind only: another kind is refused, which does not use the code
// up, so the kind it is for still registers with it, once.
func TestACodeOfAKindRegistersThatKindOnly(t *testing.T) {
	for _, kind := range kinds {
		t.Run(kind, func(t *testing.T) {
			h, ctx := app(t)
			_, cookie := registered(t, ctx, "iPhone")
			code, answer := issue(t, h, cookie, fmt.Sprintf(`{"kind":%q}`, kind))
			if answer["kind"] != kind {
				t.Errorf("the answer: %v", answer)
			}
			for _, other := range kinds {
				if other != kind {
					refuses(t, h, code, other)
				}
			}
			takes(t, h, code, kind)
			refuses(t, h, code, kind)
		})
	}
}

// A kind that is none of the three, or a body that cannot be read, is refused, and no code is issued.
func TestNoCodeIsIssuedForAKindThatIsNone(t *testing.T) {
	h, ctx := app(t)
	_, cookie := registered(t, ctx, "iPhone")
	for _, body := range []string{`{"kind":"daemon"}`, `{"kind":"Machine"}`, `{"kind":""}`, `{"kind":1}`, `{"kind":["machine"]}`, `{"kind":"machine"`} {
		if w := request(h, "POST", "/api/pairing-codes", body, cookie); w.Code != 400 {
			t.Errorf("%s: %d %s", body, w.Code, w.Body)
		}
	}
	if n, err := db.SelectOne[int64](ctx, "SELECT count(*) FROM pairing_codes"); err != nil || n != 0 {
		t.Errorf("%d codes were issued (%v)", n, err)
	}
}

// A code issued with no kind, as the apps ask for one ({}; gasho-hub took no body at all, too), registers any of the
// three, and its answer is what it was: a code and its time.
func TestACodeOfNoKindRegistersAnyKind(t *testing.T) {
	h, ctx := app(t)
	_, cookie := registered(t, ctx, "iPhone")
	for _, body := range []string{`{}`, ``, `null`, `{"kind":null}`} {
		for _, kind := range kinds {
			code, answer := issue(t, h, cookie, body)
			if len(answer) != 2 || answer["expiresAt"] == nil {
				t.Errorf("the answer to %q: %v", body, answer)
			}
			takes(t, h, code, kind)
		}
	}
}

// Revoking a device forgets the codes it issued that no one used yet, of a kind or of none; those of another device and
// of `gasho-hub pair` still register. It is so whichever way the device is revoked.
func TestRevokingADeviceForgetsTheCodesItIssued(t *testing.T) {
	for _, way := range []struct {
		name   string
		revoke func(t *testing.T, a *laravel.App, id, cookie, otherCookie string)
	}{
		{"by another browser", func(t *testing.T, a *laravel.App, id, _, otherCookie string) {
			if w := request(a, "DELETE", "/api/devices/"+id, "", otherCookie); w.Code != 200 {
				t.Fatalf("revoke: %d %s", w.Code, w.Body)
			}
		}},
		{"by itself", func(t *testing.T, a *laravel.App, _, cookie, _ string) {
			if w := request(a, "POST", "/api/logout", "{}", cookie); w.Code != 200 {
				t.Fatalf("logout: %d %s", w.Code, w.Body)
			}
		}},
		{"by the command", func(t *testing.T, a *laravel.App, id, _, _ string) {
			if out, err := command(a, "revoke", id); err != nil || out != "revoked "+id+"\n" {
				t.Fatalf("revoke: %q %v", out, err)
			}
		}},
	} {
		t.Run(way.name, func(t *testing.T) {
			a, ctx := app(t)
			id, cookie := registered(t, ctx, "iPhone")
			_, otherCookie := registered(t, ctx, "Mac")
			anyKind, _ := issue(t, a, cookie, `{}`)
			machine, _ := issue(t, a, cookie, `{"kind":"machine"}`)
			others, _ := issue(t, a, otherCookie, `{}`)
			printed := codeLine(t, a)

			way.revoke(t, a, id, cookie, otherCookie)

			refuses(t, a, anyKind, "browser")
			refuses(t, a, machine, "machine")
			takes(t, a, others, "machine")
			takes(t, a, printed, "browser")
		})
	}
}

var codeRE = regexp.MustCompile(`^registration code: ([A-HJKMNP-Z2-9]{4}-[A-HJKMNP-Z2-9]{4})\n`)

// codeLine is the code `gasho-hub pair` prints with args.
func codeLine(t *testing.T, a *laravel.App, args ...string) string {
	t.Helper()
	out, err := command(a, append([]string{"pair"}, args...)...)
	m := codeRE.FindStringSubmatch(out)
	if err != nil || m == nil {
		t.Fatalf("pair %v: %q %v", args, out, err)
	}
	return m[1]
}

// A hub.db of the version before the kinds is opened as it is: its browser is registered still, and the codes it issued
// register any kind.
func TestTheDevicesAndCodesOfTheVersionBeforeTheKindsAreKept(t *testing.T) {
	const last = "2026_12_15_120000_senju_policies"
	file := filepath.Join(t.TempDir(), "hub.db")
	before, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	ctx := before.Context(context.Background())
	steps := slices.DeleteFunc(slices.Clone(migrations.All), func(m db.Migration) bool { return cmp.Compare(m.Name, last) > 0 })
	if _, err := (db.Migrator{DB: db.From(ctx), Migrations: steps}).Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UnixMilli()
	insert := func(query string, args ...any) {
		t.Helper()
		if _, err := db.Exec(ctx, query, args...); err != nil {
			t.Fatal(err)
		}
	}
	// The rows as the version before writes them.
	const id, token = "0b0f3f0e-7a55-4a0a-9a53-1f3c1f2d9a11", "a-token"
	insert("INSERT INTO devices (id, kind, name, token_hash, created_at) VALUES (?, 'browser', 'iPhone', ?, ?)", id, auth.HashSecret(token), now)
	codes := map[string]string{"browser": "ABCD-EF23", "machine": "ABCD-EF24", "senju": "ABCD-EF25"}
	for kind, code := range codes {
		by := "device:" + id
		if kind == "browser" {
			by = "cli"
		}
		insert("INSERT INTO pairing_codes (code_hash, created_at, expires_at, created_by) VALUES (?, ?, ?, ?)", auth.HashSecret(code), now, now+600_000, by)
	}
	if err := before.Close(); err != nil {
		t.Fatal(err)
	}

	a, err := New(file)
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()
	if _, err := Migrate(context.Background(), a); err != nil {
		t.Fatal(err)
	}
	cookie := auth.DeviceCookie + "=" + id + "." + token
	if w := request(a, "GET", "/api/me", "", cookie); w.Code != 200 || !strings.Contains(w.Body.String(), `"name":"iPhone"`) {
		t.Errorf("the browser registered before: %d %s", w.Code, w.Body)
	}
	for kind, code := range codes {
		takes(t, a, code, kind)
	}
	// And it gives codes of a kind from then on.
	code, _ := issue(t, a, cookie, `{"kind":"machine"}`)
	refuses(t, a, code, "browser")
	takes(t, a, code, "machine")
}
