//go:build !linux

package main

import (
	"context"
	"errors"
)

// watchRequests is a stub for non-Linux so `go build ./...` works on the
// developer's Windows/macOS machine; the agent only runs on Ubuntu (design 2.1.1).
func watchRequests(_ context.Context, _ string, _ *agent) error {
	return errors.New("garda-host-agent: inotify watcher is Linux-only")
}
