//go:build integration

// Package coretest starts isolated production Core instances for adapter journeys.
package coretest

import (
	"context"
	"io"
	"log/slog"
	"net"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
)

const (
	lifecycleTimeout = 20 * time.Second
	readyInterval    = 10 * time.Millisecond
)

// Start returns the HTTP and NATS URLs once Core is ready and joins Core at cleanup.
func Start(t *testing.T) (string, string) {
	t.Helper()
	broker := natstest.StartServer(t)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = listener.Close() })
	config := hearthd.Config{
		HouseholdTimezone: "UTC",
		HTTPAddr:          listener.Addr().String(),
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
	}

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

	coreURL := "http://" + config.HTTPAddr
	waitReady(ctx, t, coreURL)
	return coreURL, config.NATSURL
}

func waitReady(ctx context.Context, t *testing.T, base string) {
	t.Helper()
	ctx, cancel := context.WithTimeout(ctx, lifecycleTimeout)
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
