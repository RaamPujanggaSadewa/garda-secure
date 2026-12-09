package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"os/exec"
)

// Keyless cosign verify (design note SS2.2 / D-115): the image signature must
// come from this repo's CD workflow at a vX.Y.Z tag, and the OIDC issuer must
// be GitHub Actions. Compiled in; a new identity means a new agent release.
const (
	cosignIdentityRegexp = `^https://github\.com/mikbalt/garda-secure/\.github/workflows/cd-deploy\.yml@refs/tags/v.*$`
	cosignOIDCIssuer     = "https://token.actions.githubusercontent.com"
)

// cosignBinary is the cosign executable. Overridable in tests.
var cosignBinary = "cosign"

// execCommand indirection for tests (mocks the cosign binary).
var execCommand = exec.CommandContext

// verifyImage runs `cosign verify` keyless against Fulcio+Rekor for one image
// reference (tag or digest) and fails closed on any error: missing binary,
// bad signature, or network failure. The agent calls this in the Verifying
// transition before `docker compose up` (design SS2.1.5 / D-114).
func verifyImage(ctx context.Context, imageRef string) error {
	if imageRef == "" {
		return errors.New("verify: empty image reference")
	}
	if _, err := exec.LookPath(cosignBinary); err != nil {
		return fmt.Errorf("verify: cosign binary %q not found on PATH (install cosign on the host): %w", cosignBinary, err)
	}
	cmd := execCommand(ctx, cosignBinary, "verify",
		"--certificate-identity-regexp", cosignIdentityRegexp,
		"--certificate-oidc-issuer", cosignOIDCIssuer,
		imageRef,
	)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	if err := cmd.Run(); err != nil {
		return fmt.Errorf("verify: cosign failed for %s: %w: %s", imageRef, err, stderr.String())
	}
	return nil
}
