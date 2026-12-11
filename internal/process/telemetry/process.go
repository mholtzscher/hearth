package telemetry

import (
	"context"
	"errors"
	"log/slog"
)

// ErrStart reports that telemetry could not be installed from the OTEL_*
// environment.
var ErrStart = errors.New("telemetry: start failed")

// StartProcess installs telemetry for an executable and turns a startup failure
// into the process failure every executable reports. It logs process.failed with
// stage=telemetry and error_code=telemetry_invalid, then returns ErrStart; the
// caller returns its own process failure error. On success, stop flushes the
// buffered signals at exit.
func StartProcess(ctx context.Context, app string, logger *slog.Logger) (func(), error) {
	shutdown, err := Start(ctx, app, logger)
	if err != nil {
		logger.ErrorContext(ctx, "telemetry failed",
			slog.String("event", "process.failed"),
			slog.String("stage", "telemetry"),
			slog.String("error_code", "telemetry_invalid"),
		)
		return nil, ErrStart
	}
	return func() { Flush(logger, shutdown) }, nil
}
