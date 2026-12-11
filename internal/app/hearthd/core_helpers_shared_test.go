//go:build integration || e2e

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"log/slog"
	"net"
	"testing"
)

// testCore is one Core started on a reserved loopback listener. Readiness,
// health polling, shutdown, and error inspection stay with each test.
type testCore struct {
	address string
	stop    context.CancelFunc
	errors  <-chan error
}

// startTestCore reserves a loopback listener, starts Core on it, and returns the
// address, the cancellation that stops Core, and Core's buffered result channel.
func startTestCore(
	ctx context.Context,
	t *testing.T,
	config Config,
	logger *slog.Logger,
	options runOptions,
) testCore {
	t.Helper()
	listener, listenErr := net.Listen("tcp", "127.0.0.1:0")
	if listenErr != nil {
		t.Fatal(listenErr)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().String()
	options.httpListener = listener
	config.HTTPAddr = address
	runContext, stop := context.WithCancel(ctx)
	runErrors := make(chan error, 1)
	go func() { runErrors <- runWithOptions(runContext, config, logger, options) }()
	return testCore{address: address, stop: stop, errors: runErrors}
}
