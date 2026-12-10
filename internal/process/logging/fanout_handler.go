package logging

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/contrib/bridges/otelslog"
)

// exportScope is the instrumentation scope of exported log records.
const exportScope = "github.com/mholtzscher/hearth/internal/process/logging"

// fanoutHandler writes every record to stderr and, when telemetry has
// installed a global LoggerProvider, also exports it over OTLP. Both outputs
// share the stderr level, so the exported records are exactly the stderr
// records. The exported copy carries trace context natively, and an export
// failure never fails the stderr write.
type fanoutHandler struct {
	stderr slog.Handler
	export slog.Handler
}

func newFanoutHandler(stderr slog.Handler) fanoutHandler {
	return fanoutHandler{stderr: traceHandler{stderr}, export: otelslog.NewHandler(exportScope)}
}

func (handler fanoutHandler) Enabled(ctx context.Context, level slog.Level) bool {
	return handler.stderr.Enabled(ctx, level)
}

func (handler fanoutHandler) Handle(ctx context.Context, record slog.Record) error {
	if handler.export.Enabled(ctx, record.Level) {
		_ = handler.export.Handle(ctx, record.Clone())
	}
	return handler.stderr.Handle(ctx, record)
}

func (handler fanoutHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return fanoutHandler{stderr: handler.stderr.WithAttrs(attrs), export: handler.export.WithAttrs(attrs)}
}

func (handler fanoutHandler) WithGroup(name string) slog.Handler {
	return fanoutHandler{stderr: handler.stderr.WithGroup(name), export: handler.export.WithGroup(name)}
}
