package logging

import (
	"context"
	"log/slog"
	"strings"

	"go.opentelemetry.io/contrib/bridges/otelslog"
)

// exportScope is the instrumentation scope of exported log records.
const exportScope = "github.com/mholtzscher/hearth/internal/process/logging"

// fanoutHandler writes every record to stderr and, when telemetry has
// installed a global LoggerProvider, also exports it over OTLP. Both outputs
// share the stderr level, so the exported records are exactly the stderr
// records. The exported copy carries trace context natively, and an export
// failure never fails the stderr write. Telemetry's own diagnostics, whose
// event starts with "telemetry.", stay on stderr so a failing pipeline never
// reports through itself.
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
	if handler.export.Enabled(ctx, record.Level) && !isTelemetryDiagnostic(record) {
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

// telemetryEventPrefix marks records written by the telemetry package.
const telemetryEventPrefix = "telemetry."

func isTelemetryDiagnostic(record slog.Record) bool {
	diagnostic := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key != "event" {
			return true
		}
		diagnostic = strings.HasPrefix(attr.Value.String(), telemetryEventPrefix)
		return false
	})
	return diagnostic
}
