package main

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func writeEnv(t *testing.T, body string) string {
	t.Helper()
	dir := t.TempDir()
	p := filepath.Join(dir, ".env")
	if err := os.WriteFile(p, []byte(body), 0o600); err != nil {
		t.Fatalf("write env: %v", err)
	}
	return p
}

func TestEnvFileSourceReturnsToken(t *testing.T) {
	path := writeEnv(t, `# a comment
SERVER_HOST=patrol.example.co.id
GHCR_USER=garda-releases-bot
GHCR_TOKEN=ghp_abcdef1234567890
`)
	src := &EnvFileSource{Path: path}
	user, token, err := src.Credentials(context.Background())
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if user != "garda-releases-bot" {
		t.Errorf("user: want garda-releases-bot, got %q", user)
	}
	if token != "ghp_abcdef1234567890" {
		t.Errorf("token: want ghp_abcdef1234567890, got %q", token)
	}
}

func TestEnvFileSourceDefaultUser(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=ghp_token\n")
	src := &EnvFileSource{Path: path}
	user, _, err := src.Credentials(context.Background())
	if err != nil {
		t.Fatalf("credentials: %v", err)
	}
	if user != defaultUser {
		t.Errorf("default user: want %q, got %q", defaultUser, user)
	}
}

func TestEnvFileSourceMissingToken(t *testing.T) {
	cases := map[string]string{
		"no key":      "SERVER_HOST=foo\n",
		"empty value": "GHCR_TOKEN=\n",
		"whitespace":  "GHCR_TOKEN=   \n",
		"quotes only": `GHCR_TOKEN=""` + "\n",
	}
	for name, body := range cases {
		t.Run(name, func(t *testing.T) {
			src := &EnvFileSource{Path: writeEnv(t, body)}
			if _, _, err := src.Credentials(context.Background()); !errors.Is(err, ErrTokenMissing) {
				t.Fatalf("want ErrTokenMissing, got %v", err)
			}
		})
	}
}

func TestEnvFileSourceMissingFile(t *testing.T) {
	src := &EnvFileSource{Path: filepath.Join(t.TempDir(), "absent.env")}
	_, _, err := src.Credentials(context.Background())
	if err == nil {
		t.Fatal("want error for missing file, got nil")
	}
	if errors.Is(err, ErrTokenMissing) {
		t.Fatalf("missing file must not be ErrTokenMissing: %v", err)
	}
}

// A rewrite of .env must be picked up on the next Credentials call so a
// rotation (design 2.3.4) does not need an agent restart.
func TestEnvFileSourceRereadsOnEveryCall(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=first\n")
	src := &EnvFileSource{Path: path}
	_, got, err := src.Credentials(context.Background())
	if err != nil || got != "first" {
		t.Fatalf("first: want first/nil, got %q/%v", got, err)
	}
	if err := os.WriteFile(path, []byte("GHCR_TOKEN=second\n"), 0o600); err != nil {
		t.Fatalf("rewrite: %v", err)
	}
	_, got, err = src.Credentials(context.Background())
	if err != nil || got != "second" {
		t.Fatalf("second: want second/nil, got %q/%v", got, err)
	}
}

// fakeRunner captures the arguments and stdin that would have been passed to
// `docker login` / `docker pull` and lets the test choose the outcome.
type fakeRunner struct {
	calls []fakeCall
	err   error
}

type fakeCall struct {
	name  string
	args  []string
	stdin string
}

func (r *fakeRunner) Run(_ context.Context, name string, stdin io.Reader, args ...string) error {
	c := fakeCall{name: name, args: append([]string(nil), args...)}
	if stdin != nil {
		b, _ := io.ReadAll(stdin)
		c.stdin = string(b)
	}
	r.calls = append(r.calls, c)
	return r.err
}

func clientWithRunner(src TokenSource, r *fakeRunner) *RegistryClient {
	return &RegistryClient{Source: src, runner: r}
}

func TestLoginShellsDockerLogin(t *testing.T) {
	path := writeEnv(t, "GHCR_USER=garda-releases-bot\nGHCR_TOKEN=ghp_xyz\n")
	r := &fakeRunner{}
	c := clientWithRunner(&EnvFileSource{Path: path}, r)
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("login: %v", err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("calls: want 1, got %d", len(r.calls))
	}
	got := r.calls[0]
	if got.name != "docker" {
		t.Errorf("name: want docker, got %q", got.name)
	}
	wantArgs := []string{"login", "ghcr.io", "-u", "garda-releases-bot", "--password-stdin"}
	if !argsEqual(got.args, wantArgs) {
		t.Errorf("args: want %v, got %v", wantArgs, got.args)
	}
	if got.stdin != "ghp_xyz" {
		t.Errorf("stdin: want ghp_xyz, got %q", got.stdin)
	}
}

func TestLoginFailsClosedOnMissingToken(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=\n")
	r := &fakeRunner{}
	c := clientWithRunner(&EnvFileSource{Path: path}, r)
	err := c.Login(context.Background())
	if !errors.Is(err, ErrTokenMissing) {
		t.Fatalf("want ErrTokenMissing, got %v", err)
	}
	if len(r.calls) != 0 {
		t.Errorf("must not call docker on missing token (fail-closed), got %d calls", len(r.calls))
	}
}

func TestLoginFailsClosedOnDockerError(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=ghp_x\n")
	r := &fakeRunner{err: errors.New("unauthorized")}
	c := clientWithRunner(&EnvFileSource{Path: path}, r)
	err := c.Login(context.Background())
	if err == nil {
		t.Fatal("want error, got nil")
	}
	if !strings.Contains(err.Error(), "docker login") {
		t.Errorf("error should mention docker login, got %v", err)
	}
}

func TestPullShellsDockerPullAndRejectsEmpty(t *testing.T) {
	r := &fakeRunner{}
	c := clientWithRunner(nil, r)
	if err := c.Pull(context.Background(), "ghcr.io/x/api:v1"); err != nil {
		t.Fatalf("pull: %v", err)
	}
	if len(r.calls) != 1 {
		t.Fatalf("calls: want 1, got %d", len(r.calls))
	}
	wantArgs := []string{"pull", "ghcr.io/x/api:v1"}
	if !argsEqual(r.calls[0].args, wantArgs) {
		t.Errorf("args: want %v, got %v", wantArgs, r.calls[0].args)
	}
	if err := c.Pull(context.Background(), ""); err == nil {
		t.Errorf("empty image must fail")
	}
}

func TestRegistryClientHonoursOverrides(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=ghp_y\n")
	r := &fakeRunner{}
	c := &RegistryClient{
		Source:    &EnvFileSource{Path: path},
		Registry:  "ghcr.staging.example.com",
		DockerBin: "/usr/local/bin/docker",
		runner:    r,
	}
	if err := c.Login(context.Background()); err != nil {
		t.Fatalf("login: %v", err)
	}
	if r.calls[0].name != "/usr/local/bin/docker" {
		t.Errorf("binary override not used, got %q", r.calls[0].name)
	}
	if !contains(r.calls[0].args, "ghcr.staging.example.com") {
		t.Errorf("registry override not used, got %v", r.calls[0].args)
	}
}

func TestRotateTokenTransitionsIdleToRotateAndBack(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=ghp_rot\n")
	r := &fakeRunner{}
	a := newAgent(t.TempDir())
	a.registry = clientWithRunner(&EnvFileSource{Path: path}, r)

	if err := a.rotateToken(context.Background()); err != nil {
		t.Fatalf("rotateToken: %v", err)
	}
	if got := a.currentState(); got != StateIdle {
		t.Errorf("after rotate: want idle, got %s", got)
	}
	if len(r.calls) != 1 || r.calls[0].stdin != "ghp_rot" {
		t.Errorf("expected one docker login with the new token, got %#v", r.calls)
	}
}

func TestRotateTokenRefusedWhenBusy(t *testing.T) {
	path := writeEnv(t, "GHCR_TOKEN=ghp_rot\n")
	a := newAgent(t.TempDir())
	a.registry = clientWithRunner(&EnvFileSource{Path: path}, &fakeRunner{})
	a.mu.Lock()
	a.state = StatePulling
	a.mu.Unlock()
	if err := a.rotateToken(context.Background()); err == nil || !strings.Contains(err.Error(), "pulling") {
		t.Fatalf("want refused-in-pulling, got %v", err)
	}
	if got := a.currentState(); got != StatePulling {
		t.Errorf("state must not change on refusal: got %s", got)
	}
}

func TestRotateTokenRequiresRegistryClient(t *testing.T) {
	a := newAgent(t.TempDir())
	if err := a.rotateToken(context.Background()); err == nil {
		t.Fatal("want error when registry is nil, got nil")
	}
}

// argsEqual is a small helper used in the table assertions above.
func argsEqual(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

func contains(ss []string, s string) bool {
	for _, x := range ss {
		if x == s {
			return true
		}
	}
	return false
}
