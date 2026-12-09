// GHCR private-registry credential loader (design 2.3, D-115/D-117).
//
// Owner lock C = Private: each installed host logs in to GHCR with a
// fine-grained per-customer PAT (read:packages only). The token lives in
// /opt/securepatrol/infra/.env as GHCR_TOKEN=... (mode 0600, written by
// install.sh --ghcr-token). This file implements the loader and the
// docker-login wrapper the agent calls, abstracted behind TokenSource so the
// future GitHub-App on-demand swap (design 2.3.3) is vendor-side only.
//
// Fail-closed: missing GHCR_TOKEN, an unreachable registry, or a credential
// rejected by docker login each return an error that the state machine turns
// into Failed_* or refuses to leave Idle.
//
// The loader re-reads .env on every call, so a rotation written by the API
// (design 2.3.4) is picked up WITHOUT agent restart: the API-side gate
// (platform-admin + fresh OTP) ships in PR 4; this PR exposes only the
// in-process transition (StateTokenRotate).

package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"strings"
)

// Default GHCR registry host and user, matching infra/scripts/deploy.sh:46.
const (
	defaultRegistry = "ghcr.io"
	defaultUser     = "github-actions"
)

// ErrTokenMissing is returned when the configured .env has no GHCR_TOKEN or
// an empty value. Fail-closed per design 2.3 / 2.3.6.
var ErrTokenMissing = errors.New("ghcr token missing: set GHCR_TOKEN in infra/.env (install.sh --ghcr-token, or rotate via the web UI)")

// TokenSource yields the GHCR credentials the agent uses to pull release
// images. The present PR ships EnvFileSource; a GitHub-App on-demand
// implementation (design 2.3.3 upgrade path, fleet > 50) swaps the source
// without touching the state machine.
type TokenSource interface {
	// Credentials returns the user and token to pass to `docker login`.
	// Both are freshly loaded; implementations must not cache across calls
	// so rotation (design 2.3.4) propagates without agent restart.
	Credentials(ctx context.Context) (user, token string, err error)
}

// EnvFileSource reads GHCR_TOKEN (and optional GHCR_USER) from a plain .env
// file on every Credentials call.
type EnvFileSource struct {
	// Path is the absolute path to infra/.env (0600 on real installs).
	Path string
}

// Credentials reads the env file and returns the token. A missing file,
// missing GHCR_TOKEN key, or empty value is ErrTokenMissing.
func (s *EnvFileSource) Credentials(_ context.Context) (string, string, error) {
	kv, err := readEnvFile(s.Path)
	if err != nil {
		return "", "", fmt.Errorf("read %s: %w", s.Path, err)
	}
	token := strings.TrimSpace(kv["GHCR_TOKEN"])
	if token == "" {
		return "", "", ErrTokenMissing
	}
	user := strings.TrimSpace(kv["GHCR_USER"])
	if user == "" {
		user = defaultUser
	}
	return user, token, nil
}

// readEnvFile parses the KEY=VALUE pairs we care about from a .env file. It
// is intentionally minimal: no variable expansion, no multi-line values, no
// escape processing — matching the subset install.sh writes.
func readEnvFile(path string) (map[string]string, error) {
	b, err := os.ReadFile(path) // #nosec G304 -- path comes from a flag on a root-owned install, not user input
	if err != nil {
		return nil, err
	}
	out := make(map[string]string)
	for _, raw := range strings.Split(string(b), "\n") {
		line := strings.TrimRight(raw, "\r")
		if line == "" || strings.HasPrefix(strings.TrimLeft(line, " \t"), "#") {
			continue
		}
		eq := strings.IndexByte(line, '=')
		if eq <= 0 {
			continue
		}
		key := strings.TrimSpace(line[:eq])
		val := strings.TrimSpace(line[eq+1:])
		val = strings.TrimPrefix(val, `"`)
		val = strings.TrimSuffix(val, `"`)
		out[key] = val
	}
	return out, nil
}

// commandRunner is the test seam: Run is called with the token on stdin and
// must return nil on success, or an error carrying docker's stderr in Err().
// The default implementation shells out to the `docker` binary on PATH.
type commandRunner interface {
	Run(ctx context.Context, name string, stdin io.Reader, args ...string) error
}

type execRunner struct{}

func (execRunner) Run(ctx context.Context, name string, stdin io.Reader, args ...string) error {
	cmd := exec.CommandContext(ctx, name, args...) // #nosec G204 -- name is "docker" (or a vetted DockerBin override); args are a fixed allowlist built in RegistryClient
	cmd.Stdin = stdin
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	cmd.Stdout = io.Discard
	if err := cmd.Run(); err != nil {
		msg := strings.TrimSpace(stderr.String())
		if msg == "" {
			return err
		}
		return fmt.Errorf("%w: %s", err, msg)
	}
	return nil
}

// RegistryClient wraps a TokenSource and performs `docker login` + a single
// `docker pull` sanity check against the configured registry.
type RegistryClient struct {
	Source   TokenSource
	Registry string // defaults to ghcr.io
	// DockerBin is "docker" by default; tests pass a stub binary name.
	DockerBin string
	runner    commandRunner
}

// NewRegistryClient returns a client with the production exec runner.
func NewRegistryClient(src TokenSource) *RegistryClient {
	return &RegistryClient{Source: src, runner: execRunner{}}
}

func (c *RegistryClient) registry() string {
	if c.Registry != "" {
		return c.Registry
	}
	return defaultRegistry
}

func (c *RegistryClient) docker() string {
	if c.DockerBin != "" {
		return c.DockerBin
	}
	return "docker"
}

// Login reloads credentials from the token source and runs
// `docker login <registry> -u <user> --password-stdin`.
// It fails closed on any step: missing token, docker binary absent, or the
// registry rejecting the credentials.
func (c *RegistryClient) Login(ctx context.Context) error {
	user, token, err := c.Source.Credentials(ctx)
	if err != nil {
		return err
	}
	if err := c.runner.Run(ctx, c.docker(), strings.NewReader(token),
		"login", c.registry(), "-u", user, "--password-stdin"); err != nil {
		return fmt.Errorf("docker login %s: %w", c.registry(), err)
	}
	return nil
}

// Pull runs `docker pull <image>` using whatever credentials docker already
// holds for the registry. Call Login first on the state-machine path; this is
// a thin wrapper exposed for tests and for the future `Pulling` state (PR 4).
func (c *RegistryClient) Pull(ctx context.Context, image string) error {
	if strings.TrimSpace(image) == "" {
		return errors.New("image is empty")
	}
	if err := c.runner.Run(ctx, c.docker(), nil, "pull", image); err != nil {
		return fmt.Errorf("docker pull %s: %w", image, err)
	}
	return nil
}
