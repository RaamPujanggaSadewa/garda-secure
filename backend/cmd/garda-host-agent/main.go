// Command garda-host-agent is the host-side updater daemon for a GARDA install
// (design note sections 2.1 / 2.1.5). This PR 1 ships the skeleton only:
// unix-socket listener, inotify watcher on the request directory, and the
// state machine with Idle as the only implemented state. PRs 2-5 fill the
// Planned, Pulling, Verifying, Backing_Up, Applying and Rolling_Back branches.
package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"strconv"
	"sync"
	"syscall"
	"time"

	"github.com/rs/zerolog"
	"github.com/rs/zerolog/log"
)

// State is the single update-run state tracked by the agent (design 2.1.5).
type State string

const (
	StateIdle         State = "idle"
	StatePlanned      State = "planned"
	StatePulling      State = "pulling"
	StateVerifying    State = "verifying"
	StateBackingUp    State = "backing_up"
	StateApplying     State = "applying"
	StateApplied      State = "applied"
	StateRollingBack  State = "rolling_back"
	StateRolledBack   State = "rolled_back"
	StateFailedPull   State = "failed_pull"
	StateFailedVerify State = "failed_verify"
	StateFailedBackup State = "failed_backup"
	StateNeedsHuman   State = "needs_human"
	// StateTokenRotate is the brief in-flight state during a GHCR token
	// rotation (design 2.3.4). It reloads GHCR_TOKEN from .env and runs
	// `docker login` WITHOUT an agent restart, then returns to StateIdle.
	StateTokenRotate State = "token_rotate"
)

// errNotImplemented is returned by every transition stub so PR 4 can wire
// behaviour in without changing signatures.
var errNotImplemented = errors.New("not implemented")

type agent struct {
	mu          sync.Mutex
	state       State
	requestsDir string
	// registry is the GHCR login client; nil disables the TokenRotate
	// transition (unit tests that do not exercise it leave it unset).
	registry *RegistryClient
}

func newAgent(requestsDir string) *agent {
	return &agent{state: StateIdle, requestsDir: requestsDir}
}

func (a *agent) currentState() State {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// plan transitions Idle -> Planned. Skeleton: not implemented (PR 4).
func (a *agent) plan(target string) error { return errNotImplemented }

// apply transitions Planned -> Pulling -> ... -> Applied. Skeleton: not implemented (PR 4).
func (a *agent) apply(requestID string) error { return errNotImplemented }

// rollback drives the Rolling_Back branch of the state machine. Skeleton: not implemented (PR 4).
func (a *agent) rollback(requestID string) error { return errNotImplemented }

// rotateToken is the TokenRotate transition of the state machine (design
// 2.3.4): reload GHCR_TOKEN from infra/.env and refresh `docker login`
// WITHOUT an agent restart. It must be called only after the API has already
// written the new token to .env (platform-admin + fresh OTP gate on the API
// side, PR 4); this method is the loader side.
//
// Only Idle -> TokenRotate -> Idle is allowed. A rotation during an in-flight
// update is refused (409-equivalent at the API) and here surfaces as
// errBusy so the state machine stays whole.
func (a *agent) rotateToken(ctx context.Context) error {
	a.mu.Lock()
	if a.state != StateIdle {
		state := a.state
		a.mu.Unlock()
		return fmt.Errorf("rotate_token: refused in state %s", state)
	}
	if a.registry == nil {
		a.mu.Unlock()
		return errors.New("rotate_token: registry client not configured")
	}
	a.state = StateTokenRotate
	a.mu.Unlock()

	err := a.registry.Login(ctx)

	a.mu.Lock()
	a.state = StateIdle
	a.mu.Unlock()
	return err
}

// handleRequest is called for every new file under requestsDir. PR 4 parses
// the request and calls plan/apply; the skeleton just records that one landed.
func (a *agent) handleRequest(path string) error {
	log.Info().Str("path", path).Msg("request observed (skeleton: not processed)")
	return errNotImplemented
}

// listenSocket returns the listener for the REST+SSE unix socket. When
// started under systemd with socket activation (design 2.1.1 requires a
// non-root agent, but /run is root-writable only), the socket is passed on
// fd 3 with LISTEN_FDS=1. Fallback to direct bind is for local development.
func listenSocket(fallback string) (net.Listener, error) {
	if os.Getenv("LISTEN_PID") == strconv.Itoa(os.Getpid()) && os.Getenv("LISTEN_FDS") == "1" {
		f := os.NewFile(3, "socket-activation")
		return net.FileListener(f)
	}
	_ = os.Remove(fallback)
	if err := os.MkdirAll(filepath.Dir(fallback), 0o700); err != nil {
		return nil, err
	}
	l, err := net.Listen("unix", fallback)
	if err != nil {
		return nil, err
	}
	// 0660 so the API container (same group as the agent, per design 2.1.1)
	// can connect; systemd socket activation sets the same mode in production.
	if err := os.Chmod(fallback, 0o660); err != nil { // #nosec G302 -- group-rw socket is required by design 2.1.1
		_ = l.Close()
		return nil, err
	}
	return l, nil
}

func serveSocket(ctx context.Context, l net.Listener, a *agent) error {
	mux := http.NewServeMux()
	mux.HandleFunc("/healthz", func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]string{"state": string(a.currentState())})
	})
	mux.HandleFunc("/update/plan", notImplementedHandler)
	mux.HandleFunc("/update/apply", notImplementedHandler)
	mux.HandleFunc("/update/stream", notImplementedHandler)
	srv := &http.Server{Handler: mux, ReadHeaderTimeout: 5 * time.Second}
	go func() { <-ctx.Done(); _ = srv.Close() }()
	if err := srv.Serve(l); err != nil && !errors.Is(err, http.ErrServerClosed) && !errors.Is(err, net.ErrClosed) {
		return err
	}
	return nil
}

func notImplementedHandler(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusNotImplemented)
	_, _ = w.Write([]byte(`{"error":"not_implemented","code":"not_implemented"}`))
}

func main() {
	var (
		socketPath  = flag.String("socket", "/run/garda-host-agent.sock", "Unix socket path (ignored when socket-activated)")
		requestsDir = flag.String("requests", "/srv/garda-agent/requests", "Request-file directory to watch")
		pretty      = flag.Bool("log-console", false, "Human-readable log format (dev)")
	)
	flag.Parse()

	zerolog.TimeFieldFormat = time.RFC3339Nano
	if *pretty {
		log.Logger = log.Output(zerolog.ConsoleWriter{Out: os.Stderr})
	}

	a := newAgent(*requestsDir)
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()

	l, err := listenSocket(*socketPath)
	if err != nil {
		log.Error().Err(err).Str("socket", *socketPath).Msg("listen socket")
		os.Exit(1)
	}

	errc := make(chan error, 2)
	go func() { errc <- serveSocket(ctx, l, a) }()
	go func() { errc <- watchRequests(ctx, *requestsDir, a) }()

	log.Info().
		Str("state", string(a.currentState())).
		Str("socket", l.Addr().String()).
		Str("requests", *requestsDir).
		Msg("garda-host-agent started")

	first := <-errc
	cancel()
	second := <-errc
	if first != nil {
		log.Error().Err(first).Msg("exit")
		os.Exit(1)
	}
	if second != nil {
		log.Error().Err(second).Msg("exit")
		os.Exit(1)
	}
}
