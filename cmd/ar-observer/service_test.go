package main

import (
	"context"
	"encoding/json"
	"io"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"autoresearcher/apps/observer"
	"autoresearcher/internal/observer"
)

func TestPrivateServiceLifecycle(t *testing.T) {
	home := t.TempDir()
	if err := os.Chmod(home, 0700); err != nil {
		t.Fatal(err)
	}
	t.Setenv("PATH", home) // no terminal broker
	state := filepath.Join(home, "state")
	socket := filepath.Join(state, "observe.sock")
	manifest := filepath.Join(state, "explorers-manifest.json")
	args := []string{"--ar-root", "", "--papers-root", "", "--manifest", manifest}
	index, err := parse(home, append(args, "--index-explorers"))
	if err != nil {
		t.Fatal(err)
	}
	if err := run(t.Context(), home, index); err != nil {
		t.Fatal(err)
	}
	if info, err := os.Lstat(manifest); err != nil || info.Mode() != 0600 {
		t.Fatal("manifest permissions")
	}

	options, err := parse(home, append(args, "--socket", socket, "--token-file", "", "--owner-login", "owner"))
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- run(ctx, home, options) }()
	defer func() {
		cancel()
		select {
		case err := <-done:
			if err != nil {
				t.Error(err)
			}
		case <-time.After(7 * time.Second):
			t.Error("server ignored cancellation")
		}
		if _, err := os.Lstat(socket); !os.IsNotExist(err) {
			t.Error("socket not released")
		}
	}()

	client := http.Client{Timeout: 2 * time.Second, Transport: &http.Transport{
		DialContext: func(ctx context.Context, _, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, "unix", socket)
		},
	}}
	defer client.CloseIdleConnections()
	fetch := func(path, login string) (int, []byte) {
		t.Helper()
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, "http://observer"+path, nil)
		if err != nil {
			t.Fatal(err)
		}
		req.Header.Set("Tailscale-User-Login", login)
		res, err := client.Do(req)
		if err != nil {
			return 0, nil
		}
		defer res.Body.Close()
		b, err := io.ReadAll(res.Body)
		if err != nil {
			t.Fatal(err)
		}
		if res.Header.Get("Cache-Control") != "no-store" || res.Header.Get("Access-Control-Allow-Origin") != "" {
			t.Error("missing private response policy")
		}
		return res.StatusCode, b
	}
	deadline := time.Now().Add(5 * time.Second)
	for {
		status, b := fetch("/api/snapshot", "owner")
		if status == 200 {
			var snap observer.Snapshot
			if json.Unmarshal(b, &snap) != nil || snap.ServerEpoch == "" || snap.HerdrOK || snap.Stale || snap.Metrics.Events != 0 || snap.Metrics.Owner != "unknown / manual" {
				t.Fatal("invalid initial snapshot")
			}
			break
		}
		if time.Now().After(deadline) {
			t.Fatalf("server not ready (status %d)", status)
		}
		time.Sleep(10 * time.Millisecond)
	}
	if status, _ := fetch("/", "wrong"); status != 403 {
		t.Fatal("unprotected web assets")
	}
	if observerui.HasBundle() {
		if status, b := fetch("/", "owner"); status != 200 || !strings.Contains(string(b), "/assets/") {
			t.Fatal("missing embedded Vite bundle")
		}
	} else if status, _ := fetch("/", "owner"); status != 404 {
		t.Fatalf("expected 404 without built Vite bundle, got %d", status)
	}
	if status, _ := fetch("/api/herdr/t1/tail", "owner"); status != 503 {
		t.Fatal("missing broker did not fail closed")
	}
}
