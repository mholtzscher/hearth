package hearthd

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net"
	"net/http"
	"time"

	"go.opentelemetry.io/otel/trace"
)

const httpReadHeaderTimeout = 5 * time.Second

// serveHTTP binds the configured address, serves the assembled handler, and
// returns when the process context is canceled or the server stops. Binding
// explicitly keeps http_listening truthful: a bind failure never produces that
// event. Deferred shutdown keeps HTTP serving draining readiness until workers
// finish, so cancellation is a clean stop rather than a staged failure.
// Serving ends the startup span.
func serveHTTP(
	ctx context.Context,
	config Config,
	shutdown *coreShutdown,
	handler http.Handler,
	logger *slog.Logger,
	listener net.Listener,
	startup trace.Span,
) error {
	if listener == nil {
		var listenErr error
		listener, listenErr = (&net.ListenConfig{}).Listen(ctx, "tcp", config.HTTPAddr)
		if listenErr != nil {
			return failStage("http_listen", listenErr)
		}
	}
	logger.InfoContext(
		ctx,
		"core HTTP listening",
		slog.String("event", "core.http_listening"),
		slog.String("http_addr", listener.Addr().String()),
	)
	server := &http.Server{Handler: handler, ReadHeaderTimeout: httpReadHeaderTimeout}
	shutdown.server = server
	serverErrors := make(chan error, 1)
	go func() {
		serverErrors <- server.Serve(listener)
	}()
	startup.End()

	select {
	case err := <-serverErrors:
		if !errors.Is(err, http.ErrServerClosed) {
			return failStage("serve_http", fmt.Errorf("serve HTTP: %w", err))
		}
		return nil
	case <-shutdown.heldStateWorker.Closed():
		workerErr := shutdown.heldStateWorker.Wait(context.Background())
		if workerErr == nil {
			workerErr = errors.New("held-state scheduler stopped unexpectedly")
		}
		return failStage("held_state_scheduler", workerErr)
	case <-shutdown.scheduleWorker.Closed():
		select {
		case <-ctx.Done():
			return nil
		default:
		}
		workerErr := shutdown.scheduleWorker.Wait(context.Background())
		if workerErr == nil {
			workerErr = errors.New("automation schedule worker stopped unexpectedly")
		}
		return failStage("automation_schedule", workerErr)
	case <-ctx.Done():
		return nil
	}
}
