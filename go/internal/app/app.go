// SPDX-FileCopyrightText: 2026 4rtofl
//
// SPDX-License-Identifier: MPL-2.0

// Package app is the Laravel Go application of gasho-hub: its database, its migrations, its HTTP API (/api/...) and
// its commands. The WebSocket relay (package ws), the plugins' files (package files) and the timers (package
// timers) are not part of it: they are plain net/http and Go, put in front of it or beside it (package serve).
package app

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"strings"

	laravel "go.laravel.com"
	"go.laravel.com/config"
	"go.laravel.com/console"
	"go.laravel.com/db"
	"go.laravel.com/db/sqlite"
	"go.laravel.com/middleware"
	"go.laravel.com/routing"
	"go.laravel.com/web"

	"github.com/4rtofl/Gasho.Hub/go/internal/hubdb"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/migrations"
	"github.com/4rtofl/Gasho.Hub/go/internal/origins"
	"github.com/4rtofl/Gasho.Hub/go/internal/sys"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// New makes the application on the database dbFile (hub.db). Its folder is made if it is not there.
func New(dbFile string) (*laravel.App, error) {
	options, err := Options(dbFile)
	if err != nil {
		return nil, err
	}
	if err := sys.MkdirAll(options.Env.String("APP_BASE_PATH", "")); err != nil {
		return nil, err
	}
	// The registrations are in it: this user's alone on Windows, which has no umask.
	if err := sys.OwnFiles(dbFile, dbFile+"-wal", dbFile+"-shm"); err != nil {
		return nil, err
	}
	return laravel.New(options)
}

// Options configures the application on the database dbFile. What it reads is set here rather than left to a .env,
// so that no stray file changes which database it opens: laravel.New would otherwise read the .env of the first
// folder upward from the working directory that has a go.mod (config.Root), which for an installed gasho-hub is
// wherever it was started.
func Options(dbFile string) (laravel.Options, error) {
	file, err := filepath.Abs(dbFile)
	if err != nil {
		return laravel.Options{}, err
	}
	if strings.ContainsAny(file, "?#") {
		// The SQLite driver takes what follows "?" in its URL for parameters.
		return laravel.Options{}, fmt.Errorf("%s: the name of the database may not have ? or #", file)
	}
	// Only these: Laravel Go would read any setting of the shell it knows (LOG_LEVEL, APP_DEBUG, DB_*, ...), and a
	// value it cannot take stops every command, though gasho-hub has its own settings (GASHO_*) and documents none of
	// Laravel's.
	vars := map[string]string{
		"APP_ENV": "production",
		// synchronous(NORMAL), on every connection of the pool: under WAL a commit then waits for no fsync (only a
		// checkpoint does), so the relay's one goroutine, which writes each hook event and session list, does not
		// wait for the disk. A crash of gasho-hub loses nothing; one of the OS or a power cut may lose the last
		// commits, which is accepted (4rtofl/Gasho.Epic#41).
		"DATABASE_URL": "sqlite:" + file + "?_pragma=synchronous(NORMAL)",
		// The application's own folder (its public/ and storage/) is the database's, not the working directory's.
		"APP_BASE_PATH": filepath.Dir(file),
	}
	return laravel.Options{
		Env: config.NewEnv(vars),
		// What it reports (a request that failed, or panicked) is said as the rest is.
		Logger:     hublog.Slog(),
		Drivers:    []db.Driver{sqlite.Driver},
		Migrations: migrations.All,
		Commands:   []laravel.Command{&CheckDB{}, &Pair{}, &Devices{}, &Revoke{}},
		Routes:     laravel.Routes{API: api},
		Middleware: func(m *laravel.Middleware, cfg *config.Config) {
			// The TypeScript gasho-hub serves any host name (a LAN address, a tailnet name) and limits who may
			// connect by their address instead (netallow.ts); TrustHosts would answer 400 to any host but APP_URL's.
			// The others change what the TypeScript gasho-hub answers: SecurityHeaders adds headers, HandleCORS
			// answers every other origin (cors, put in its place, answers the allowed ones only),
			// PreventRequestsDuringMaintenance answers 503 in maintenance, SpoofMethods takes a
			// method from a form field, TrimStrings and ConvertEmptyStrings change the input.
			// The kernel takes the X-Forwarded-* headers away from any proxy not trusted; the TypeScript gasho-hub
			// reads X-Forwarded-Proto from anyone, to mark the device cookie Secure behind an HTTPS proxy (Tailscale
			// serve and the like), as the Laravel Rust gasho-hub trusts every proxy for. Who sent a request for the
			// limits stays the socket's address (RemoteAddr, which the kernel leaves).
			m.Proxies = []string{"*"}
			m.Remove(
				middleware.SecurityHeaders{},
				middleware.TrustHosts{},
				middleware.HandleCORS{},
				middleware.PreventRequestsDuringMaintenance{},
				middleware.SpoofMethods{},
				middleware.TrimStrings{},
				middleware.ConvertEmptyStrings{},
			)
			m.Global.Prepend(cors{})
		},
	}, nil
}

// allowed is who may use the API from a browser's page (AllowOrigins); gasho-hub's own origin only until it is set.
var allowed origins.Policy

// AllowOrigins sets which pages may use the API from a browser (package origins), as start reads them of hub.env.
func AllowOrigins(p origins.Policy) { allowed = p }

// cors answers the pages of the origins allowed (gasho-web's, and those added) with Laravel Go's HandleCORS, with
// credentials: a preflight before the routes, and the Access-Control-* headers on the answer. HandleCORS takes the
// origins it allows as a list or patterns, not by the request's Host (gasho-web's origin is the host name the screen
// was opened at, on its own port), so this decides first whom it answers. Another origin gets no such headers (a
// browser does not let the page read the answer), and is refused when it carries a cookie (origins.Policy.Refuses).
type cors struct{}

var allowedCORS = middleware.HandleCORS{
	Paths:            []string{"api/*"},
	AllowCredentials: true,
	MaxAge:           origins.PreflightMaxAge,
}

func (cors) Handle(r *web.Request, next web.Next) *web.Response {
	origin := r.Header.Get("Origin")
	if origin == "" || !r.Is(allowedCORS.Paths...) {
		return next(r)
	}
	switch allowed.Check(origin, r.Host) {
	case origins.Allowed:
		return allowedCORS.Handle(r, next)
	case origins.Refused:
		if allowed.Refuses(r.Request) {
			// As checkSameOrigin says it.
			if _, ok := ws.URLHost(origin); !ok {
				return Error(http.StatusForbidden, "bad origin")
			}
			return Error(http.StatusForbidden, "cross-origin request")
		}
	}
	return next(r)
}

// Migrate opens the application's database for this gasho-hub (hubdb.Migrate) and returns how many migrations ran.
func Migrate(ctx context.Context, a *laravel.App) (int, error) {
	return hubdb.Migrate(a.Context(ctx), migrations.All)
}

// ---- the API ----

// api is the routes of the API (/api/...). Each answers its own method only; any other is "not found", as the
// TypeScript gasho-hub answers.
func api(route *routing.Router, _ *config.Config) {
	limiter := newPairLimiter()
	route.Any("/health", health)
	route.Any("/pair", func(r *web.Request) *web.Response { return pair(r, limiter) })
	route.Any("/me", me)
	route.Any("/logout", logout)
	route.Any("/devices", devices)
	route.Any("/pairing-codes", pairingCodes)
	route.Any("/devices/{id}", device)
	// As many worktrees as the person ever named, each a field: more than Laravel Go takes of a request.
	route.Any("/handover", handOver).Limits(web.Limits{Body: maxHandover, Fields: web.NoLimit})
	route.Fallback(notFound)
}

// Error is an error of the API, answered as {"error": message}.
func Error(status int, message string) *web.Response {
	return JSON(status, map[string]string{"error": message})
}

// JSON is an answer of the API, as the TypeScript gasho-hub writes one.
func JSON(status int, body any) *web.Response {
	return web.JSON(body).
		WithStatus(status).
		WithHeader("Content-Type", "application/json; charset=utf-8").
		WithHeader("Cache-Control", "no-store")
}

func logError(format string, args ...any) { hublog.Errorf(format, args...) }

func notFound(*web.Request) *web.Response { return Error(http.StatusNotFound, "not found") }

// health answers with the version too: an update checks that the new version answers. A screen compares protocol with
// the range it can use.
func health(r *web.Request) *web.Response {
	if r.Method != http.MethodGet {
		return notFound(r)
	}
	// A struct, for the order of the TypeScript gasho-hub's keys (Laravel Go writes a map's keys in no set order). No
	// release channel any more (4rtofl/Gasho.Hub#333): a gasho-web that reads one takes none for the latest.
	return JSON(http.StatusOK, struct {
		OK       bool   `json:"ok"`
		Version  string `json:"version"`
		Protocol int    `json:"protocol"`
	}{true, version.Version, version.Protocol})
}

// ---- the commands ----

// CheckDB is `check-db <file>`: an update checks that this version opens (and migrates) a copy of the database. The
// application is made on that file (main), so the command opens the application's database.
type CheckDB struct{}

func (*CheckDB) Name() string { return "check-db" }
func (*CheckDB) Description() string {
	return "Open (and migrate) a hub.db as this version would, and say ok"
}
func (*CheckDB) Arguments() []laravel.Argument {
	return []laravel.Argument{{Name: "FILE", Description: "The hub.db to check", Required: true}}
}

func (*CheckDB) Run(ctx context.Context, c *console.Console) error {
	if _, err := hubdb.Migrate(ctx, migrations.All); err != nil {
		return err
	}
	_, err := fmt.Fprintln(c.Stdout(), "ok")
	return err
}
