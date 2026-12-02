package handler

import (
	"testing"
	"time"
)

// A kept copy that is not the final signed one never downloads under the final's name.
func TestPackDispositionMarksTheOpenCopy(t *testing.T) {
	const site = "6f1c0a52-0a8c-4a39-8f0e-0e8f2f3f0001"
	if got, want := packDisposition(site, "2026-10", "en", true), `attachment; filename="proof-pack-6f1c0a52-2026-10-en.pdf"`; got != want {
		t.Errorf("final: %s, want %s", got, want)
	}
	if got, want := packDisposition(site, "2026-10", "id", false), `attachment; filename="proof-pack-6f1c0a52-2026-10-id.open.pdf"`; got != want {
		t.Errorf("open: %s, want %s", got, want)
	}
}

// Export and Collect may each take the statement timeout; the whole read must not be cut at one.
func TestPackReadDeadlineCoversTwoReads(t *testing.T) {
	if got := packReadDeadline(60 * time.Second); got < 120*time.Second {
		t.Fatalf("deadline %v is shorter than two statement timeouts", got)
	}
}
