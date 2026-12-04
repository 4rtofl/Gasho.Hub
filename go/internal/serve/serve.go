// Package serve starts gasho-hub (`start`), as src/serve.rs of the Rust gasho-hub does: it binds the port, opens
// hub.db (and migrates it), makes the Laravel Go application, and serves with a plain net/http server, in front of
// the application, the relay (a request to open a WebSocket), the API (/api/..., the application) and the files of the
// screen (any other path). The timers run beside it, outside Laravel Go (package timers).
//
// The application is an http.Handler (*laravel.App); App.Serve would make the server itself with the application as
// its only handler, and run Laravel Go's own Ticks, so gasho-hub makes its own http.Server instead.
package serve

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	laravel "go.laravel.com"

	"github.com/4rtofl/Gasho.Hub/go/internal/app"
	"github.com/4rtofl/Gasho.Hub/go/internal/config"
	"github.com/4rtofl/Gasho.Hub/go/internal/files"
	"github.com/4rtofl/Gasho.Hub/go/internal/hublog"
	"github.com/4rtofl/Gasho.Hub/go/internal/relay"
	"github.com/4rtofl/Gasho.Hub/go/internal/timers"
	"github.com/4rtofl/Gasho.Hub/go/internal/version"
	"github.com/4rtofl/Gasho.Hub/go/internal/ws"
)

// ErrPortInUse is the error of a port another program listens on (another Gasho server, the one being replaced and
// still running). It is not a failure of a version on trial: the service tries again.
var ErrPortInUse = errors.New("port in use")

// Start serves until ctx ends, then stops taking connections and starting timers, and waits for the requests, the
// WebSocket connections and the timers' runs in progress within one deadline (Laravel Go's server shutdown timeout:
// 20 s, as no setting of the shell reaches it).
func Start(ctx context.Context, cfg config.Config) error {
	// Before the database: another Gasho server on the port is not a failure of this version.
	listener, err := Bind(cfg.Host, cfg.Port)
	if err != nil {
		return err
	}
	defer listener.Close()
	application, err := app.New(cfg.DBFile)
	if err != nil {
		return err
	}
	defer application.Close()
	if _, err := app.Migrate(ctx, application); err != nil {
		return err
	}

	// The WebSocket connections end when the server stops (a hijacked connection is not one that Shutdown waits for).
	relayCtx, stopRelay := context.WithCancel(context.Background())
	defer stopRelay()
	hub, err := relay.New(application.Context(context.Background()))
	if err != nil {
		return err
	}
	relay := &ws.Relay{Serve: hub.Serve, Context: relayCtx}
	server := &http.Server{
		Handler:           Handler(application, relay, &files.Files{WebDist: cfg.WebDist}),
		ReadHeaderTimeout: 10 * time.Second,
	}
	logger := slog.New(slog.NewTextHandler(os.Stderr, nil))
	// The timers' runs reach the database through the application's context, not through a request's.
	running := timers.Start(application.Context(context.Background()), logger, Timers()...)

	hublog.Logf("gasho-hub %s listening on %s (db: %s)", version.Version, listener.Addr(), cfg.DBFile)
	served := make(chan error, 1)
	go func() { served <- server.Serve(listener) }()
	select {
	case err := <-served:
		_ = running.Stop(context.Background())
		return err
	case <-ctx.Done():
	}
	return stop(application, server, stopRelay, relay, running)
}

// Timers are the timers of gasho-hub: none yet. Old rows forgotten every hour, the plugin catalog read every 6 hours
// and the latest versions looked up every 30 minutes (src/timers.rs) are moved in the next step of Gasho.Hub#13.
func Timers() []timers.Timer { return nil }

func stop(application *laravel.App, server *http.Server, stopRelay func(), relay *ws.Relay, running *timers.Running) error {
	timeout := application.Config().Server.ShutdownTimeout
	hublog.Logf("stopping (waiting up to %s)", timeout)
	deadline, cancel := context.WithTimeout(context.Background(), timeout)
	defer cancel()
	var requests, connections, runs error
	var wait sync.WaitGroup
	wait.Go(func() {
		if requests = server.Shutdown(deadline); requests != nil {
			_ = server.Close()
		}
	})
	wait.Go(func() {
		stopRelay()
		connections = relay.Wait(deadline)
	})
	wait.Go(func() { runs = running.Stop(deadline) })
	wait.Wait()
	if requests != nil || connections != nil || runs != nil {
		hublog.Logf("stopped with work still in progress (requests: %v, connections: %v, timers: %v)", requests, connections, runs)
	} else {
		hublog.Log("stopped")
	}
	return nil
}

// Bind listens on host:port. A port in use is said as such (ErrPortInUse).
func Bind(host string, port int) (net.Listener, error) {
	address := net.JoinHostPort(host, strconv.Itoa(port))
	listener, err := net.Listen("tcp", address)
	if errors.Is(err, syscall.EADDRINUSE) {
		return nil, portInUse(fmt.Sprintf("port %d on %s is in use (another Gasho server?); trying again later", port, host))
	}
	if err != nil {
		return nil, fmt.Errorf("%s: %w", address, err)
	}
	return listener, nil
}

// portInUse is ErrPortInUse, said with the port and the host.
type portInUse string

func (e portInUse) Error() string        { return string(e) }
func (e portInUse) Is(target error) bool { return target == ErrPortInUse }

// Handler says which part answers a request: the relay for a request to open a WebSocket, the application for /api/,
// and the files of the screen for any other path.
func Handler(api, relay, screen http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.Header.Values("Upgrade") != nil:
			relay.ServeHTTP(w, r)
		case strings.HasPrefix(r.URL.EscapedPath(), "/api/"):
			api.ServeHTTP(w, r)
		default:
			screen.ServeHTTP(w, r)
		}
	})
}
