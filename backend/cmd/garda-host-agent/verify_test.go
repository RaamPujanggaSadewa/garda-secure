package main

import (
	"context"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestHelperProcess stands in for the cosign binary. Behaviour is driven by
// env vars set in each test (GO_WANT_HELPER_PROCESS=1 + HELPER_MODE).
func TestHelperProcess(t *testing.T) {
	if os.Getenv("GO_WANT_HELPER_PROCESS") != "1" {
		return
	}
	switch os.Getenv("HELPER_MODE") {
	case "ok":
		os.Exit(0)
	case "bad-signature":
		os.Stderr.WriteString("Error: no matching signatures\n")
		os.Exit(1)
	case "network":
		os.Stderr.WriteString("Error: failed to fetch Rekor entries: dial tcp: i/o timeout\n")
		os.Exit(1)
	default:
		os.Stderr.WriteString("unknown HELPER_MODE\n")
		os.Exit(2)
	}
}

func fakeCosignRunner(mode string) func(ctx context.Context, name string, args ...string) *exec.Cmd {
	return func(ctx context.Context, name string, args ...string) *exec.Cmd {
		helper := []string{"-test.run=TestHelperProcess", "--", name}
		helper = append(helper, args...)
		cmd := exec.CommandContext(ctx, os.Args[0], helper...)
		cmd.Env = append(os.Environ(), "GO_WANT_HELPER_PROCESS=1", "HELPER_MODE="+mode)
		return cmd
	}
}

// swapCosign points the module at an executable file that exists (to pass the
// LookPath check) and installs a fake runner in its place.
func swapCosign(t *testing.T, mode string) {
	t.Helper()
	dir := t.TempDir()
	name := "cosign"
	if runtimeIsWindows() {
		name = "cosign.exe"
	}
	path := filepath.Join(dir, name)
	if err := os.WriteFile(path, []byte("x"), 0o755); err != nil { // #nosec G306 -- test fixture
		t.Fatalf("write fake cosign: %v", err)
	}
	prevBin, prevExec := cosignBinary, execCommand
	cosignBinary = path
	execCommand = fakeCosignRunner(mode)
	t.Cleanup(func() { cosignBinary = prevBin; execCommand = prevExec })
}

func runtimeIsWindows() bool {
	return strings.Contains(strings.ToLower(os.Getenv("OS")), "windows") || os.PathSeparator == '\\'
}

func TestVerifyImage_EmptyRefFails(t *testing.T) {
	if err := verifyImage(context.Background(), ""); err == nil {
		t.Fatal("empty ref: want error, got nil")
	}
}

func TestVerifyImage_MissingBinaryFailsWithActionableMessage(t *testing.T) {
	prev := cosignBinary
	cosignBinary = filepath.Join(t.TempDir(), "nonexistent-cosign-binary")
	t.Cleanup(func() { cosignBinary = prev })

	err := verifyImage(context.Background(), "ghcr.io/example/img:v1.0.0")
	if err == nil {
		t.Fatal("missing binary: want error, got nil")
	}
	msg := err.Error()
	if !strings.Contains(msg, "cosign") || !strings.Contains(msg, "install cosign on the host") {
		t.Errorf("missing binary: message not actionable: %q", msg)
	}
}

func TestVerifyImage_Success(t *testing.T) {
	swapCosign(t, "ok")
	if err := verifyImage(context.Background(), "ghcr.io/mikbalt/securepatrol/api:v1.0.0"); err != nil {
		t.Fatalf("success case: want nil, got %v", err)
	}
}

func TestVerifyImage_BadSignatureFailsClosed(t *testing.T) {
	swapCosign(t, "bad-signature")
	err := verifyImage(context.Background(), "ghcr.io/mikbalt/securepatrol/api:v1.0.0")
	if err == nil {
		t.Fatal("bad signature: want error, got nil")
	}
	if !strings.Contains(err.Error(), "no matching signatures") {
		t.Errorf("bad signature: cosign stderr not surfaced: %q", err.Error())
	}
}

func TestVerifyImage_NetworkErrorFailsClosed(t *testing.T) {
	swapCosign(t, "network")
	err := verifyImage(context.Background(), "ghcr.io/mikbalt/securepatrol/api:v1.0.0")
	if err == nil {
		t.Fatal("network error: want error, got nil")
	}
	if !strings.Contains(err.Error(), "Rekor") {
		t.Errorf("network error: stderr not surfaced: %q", err.Error())
	}
}

// TestVerifyImage_CommandShape locks the cosign CLI contract (identity regex +
// OIDC issuer), so a regex drift is caught at test time instead of at a
// customer-site update.
func TestVerifyImage_CommandShape(t *testing.T) {
	var captured []string
	prevBin, prevExec := cosignBinary, execCommand
	cosignBinary = mustFakeBinary(t)
	execCommand = func(ctx context.Context, name string, args ...string) *exec.Cmd {
		captured = append([]string{name}, args...)
		return fakeCosignRunner("ok")(ctx, name, args...)
	}
	t.Cleanup(func() { cosignBinary = prevBin; execCommand = prevExec })

	if err := verifyImage(context.Background(), "ghcr.io/mikbalt/securepatrol/api@sha256:deadbeef"); err != nil {
		t.Fatalf("verify: %v", err)
	}
	joined := strings.Join(captured, " ")
	for _, want := range []string{
		"verify",
		"--certificate-identity-regexp",
		cosignIdentityRegexp,
		"--certificate-oidc-issuer",
		cosignOIDCIssuer,
		"ghcr.io/mikbalt/securepatrol/api@sha256:deadbeef",
	} {
		if !strings.Contains(joined, want) {
			t.Errorf("command shape: missing %q in %q", want, joined)
		}
	}
}

func mustFakeBinary(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	name := "cosign"
	if runtimeIsWindows() {
		name = "cosign.exe"
	}
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, []byte("x"), 0o755); err != nil { // #nosec G306 -- test fixture
		t.Fatalf("write: %v", err)
	}
	return p
}
