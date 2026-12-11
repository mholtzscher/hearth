package accuweather

import (
	"context"
	"errors"
	"log/slog"
	"net/http"

	allergy "github.com/mholtzscher/hearth/adapters/accuweather/provider"
	"github.com/mholtzscher/hearth/internal/process/lifecycle"
	"github.com/mholtzscher/hearth/internal/process/telemetry"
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
		SoftwareVersion: telemetry.Version,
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
	polling := lifecycle.StartWorker(runContext, instance.Run)
	watcher := lifecycle.StartWorker(runContext, session.Wait)
	select {
	case <-ctx.Done():
	case <-polling.Closed():
	case <-watcher.Closed():
	}
	cancel()
	// HTTP is cancelable. Join the workers before releasing NATS.
	joinContext := context.WithoutCancel(ctx)
	pollErr := polling.Wait(joinContext)
	watchErr := watcher.Wait(joinContext)
	for _, result := range []error{pollErr, watchErr} {
		if result != nil && !errors.Is(result, context.Canceled) {
			return result
		}
	}
	return nil
}
