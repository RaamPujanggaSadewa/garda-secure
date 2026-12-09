package main

import (
	"context"
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"path/filepath"
	"testing"
	"time"
)

func TestInitialStateIsIdle(t *testing.T) {
	a := newAgent(t.TempDir())
	if got := a.currentState(); got != StateIdle {
		t.Fatalf("initial state: want %s, got %s", StateIdle, got)
	}
}

func TestTransitionStubsReturnNotImplemented(t *testing.T) {
	a := newAgent(t.TempDir())
	cases := []struct {
		name string
		run  func() error
	}{
		{"plan", func() error { return a.plan("v1.0.0") }},
		{"apply", func() error { return a.apply("req-1") }},
		{"rollback", func() error { return a.rollback("req-1") }},
		{"handleRequest", func() error { return a.handleRequest("/tmp/x.json") }},
	}
	for _, tc := range cases {
		if err := tc.run(); !errors.Is(err, errNotImplemented) {
			t.Errorf("%s: want errNotImplemented, got %v", tc.name, err)
		}
	}
}

func TestSocketServesHealthzAndRefusesUnimplemented(t *testing.T) {
	sockPath := filepath.Join(t.TempDir(), "agent.sock")
	a := newAgent(t.TempDir())
	l, err := listenSocket(sockPath)
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = l.Close() })

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(cancel)
	go func() { _ = serveSocket(ctx, l, a) }()

	client := &http.Client{
		Transport: &http.Transport{
			DialContext: func(_ context.Context, _, _ string) (net.Conn, error) {
				return net.Dial("unix", sockPath)
			},
		},
		Timeout: 2 * time.Second,
	}

	resp, err := client.Get("http://unix/healthz")
	if err != nil {
		t.Fatalf("healthz: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("healthz status: want 200, got %d", resp.StatusCode)
	}
	var body map[string]string
	if err := json.NewDecoder(resp.Body).Decode(&body); err != nil {
		t.Fatalf("healthz decode: %v", err)
	}
	if body["state"] != string(StateIdle) {
		t.Errorf("healthz state: want %s, got %s", StateIdle, body["state"])
	}

	for _, path := range []string{"/update/plan", "/update/apply", "/update/stream"} {
		resp, err := client.Post("http://unix"+path, "application/json", nil)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		if resp.StatusCode != http.StatusNotImplemented {
			t.Errorf("%s: want 501, got %d", path, resp.StatusCode)
		}
		resp.Body.Close()
	}
}
