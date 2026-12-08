package accuweather

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	allergy "github.com/mholtzscher/hearth/adapters/accuweather/provider"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

func Run(ctx context.Context, config Config, logger *slog.Logger) error {
	return run(ctx, config, logger, nil)
}

func run(ctx context.Context, config Config, logger *slog.Logger, transport http.RoundTripper) error {
	if err := config.Validate(); err != nil {
		return err
	}
	key, err := loadAPIKey()
	if err != nil {
		return err
	}
	runtimeConfig, err := config.runtimeConfig()
	if err != nil {
		return err
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if logger == nil {
		logger = slog.Default()
	}
	process := logger.With(slog.String("component", "process"))
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID:       config.AdapterID,
		SoftwareName:    SoftwareName,
		SoftwareVersion: "0.1.0",
		NATSURL:         config.NATSURL,
		Logger:          logger,
	})
	if err != nil {
		return err
	}
	defer func() {
		if closeErr := session.Close(); closeErr != nil && !errors.Is(closeErr, adapter.ErrRuntimeFenced) {
			process.WarnContext(ctx, "process cleanup failed", slog.String("event", "process.cleanup_failed"),
				slog.String("stage", "session_close"), slog.String("error_code", "cleanup_failed"))
		}
	}()
	instance, err := allergy.New(session, runtimeConfig, key, transport, logger)
	if err != nil {
		return err
	}
	runContext, cancel := context.WithCancel(ctx)
	defer cancel()
	polling := startWorker(runContext, instance.Run)
	watcher := startWorker(runContext, session.Wait)
	select {
	case <-ctx.Done():
	case <-polling.closed:
	case <-watcher.closed:
	}
	cancel()
	// HTTP is cancelable. Join the workers before releasing NATS.
	joinContext := context.WithoutCancel(ctx)
	pollErr := polling.wait(joinContext)
	watchErr := watcher.wait(joinContext)
	for _, result := range []error{pollErr, watchErr} {
		if result != nil && !errors.Is(result, context.Canceled) {
			return result
		}
	}
	return nil
}

// worker owns completion of one process worker. The adapter keeps this local
// rather than depending on Core's process lifecycle package.
type worker struct {
	closed chan struct{}
	err    error // Published by closing closed; read only after joining.
}

// startWorker runs work once with a child of ctx. The worker must join any
// goroutines it starts before returning. Panics are not recovered.
func startWorker(ctx context.Context, work func(context.Context) error) *worker {
	workerContext, cancel := context.WithCancel(ctx)
	handle := &worker{closed: make(chan struct{})}
	go func() {
		defer close(handle.closed)
		defer cancel()
		handle.err = work(workerContext)
	}()
	return handle
}

// wait returns the worker's terminal error unchanged, or ctx.Err() if waiting
// ends first. It does not cancel the worker.
func (handle *worker) wait(ctx context.Context) error {
	select {
	case <-handle.closed:
		return handle.err
	case <-ctx.Done():
		return ctx.Err()
	}
}
