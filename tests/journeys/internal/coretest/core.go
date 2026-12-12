//go:build integration

// Package coretest starts isolated production Core instances for adapter journeys.
package coretest

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
)

const (
	lifecycleTimeout       = 20 * time.Second
	configuredReadyTimeout = 15 * time.Second
	readyInterval          = 10 * time.Millisecond
)

// Start returns the HTTP and NATS URLs once Core is ready and joins Core at cleanup.
func Start(t *testing.T) (string, string) {
	t.Helper()
	broker := natstest.StartServer(t)
	config := hearthd.Config{
		HouseholdTimezone: "UTC",
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
	}
	address := start(t, config, lifecycleTimeout)
	return "http://" + address, config.NATSURL
}

// StartWithConfig returns Core's loopback host:port, overriding config.HTTPAddr.
// The caller supplies the broker and database; cleanup joins Core before releasing them.
func StartWithConfig(t *testing.T, config hearthd.Config) string {
	t.Helper()
	return start(t, config, configuredReadyTimeout)
}

func start(t *testing.T, config hearthd.Config, readyTimeout time.Duration) string {
	t.Helper()
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	config.HTTPAddr = listener.Addr().String()

	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() {
		defer cancel()
		done <- hearthd.RunOnListener(ctx, config, slog.New(slog.DiscardHandler), listener)
	}()
	t.Cleanup(func() {
		cancel()
		var runErr error
		select {
		case runErr = <-done:
		case <-time.After(lifecycleTimeout):
			t.Error("Core failed to join")
			runErr = <-done
		}
		if runErr != nil {
			t.Errorf("Core exited: %v", runErr)
		}
	})

	waitReady(ctx, t, "http://"+config.HTTPAddr, readyTimeout)
	return config.HTTPAddr
}

func waitReady(ctx context.Context, t *testing.T, base string, timeout time.Duration) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	ticker := time.NewTicker(readyInterval)
	defer ticker.Stop()
	for {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/readyz", nil)
		if err != nil {
			t.Fatal(err)
		}
		resp, err := http.DefaultClient.Do(req)
		if err == nil {
			_, readErr := io.Copy(io.Discard, resp.Body)
			_ = resp.Body.Close()
			if readErr == nil && resp.StatusCode == http.StatusOK {
				return
			}
		}
		select {
		case <-ctx.Done():
			t.Fatalf("waiting for Core readiness: %v", ctx.Err())
		case <-ticker.C:
		}
	}
}

// Request sends an HTTP request with an optional JSON body and returns the status and raw response body.
func Request(
	ctx context.Context,
	client *http.Client,
	address, method, path, body string,
) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, err
}
