package logging

import (
	"context"
	"log/slog"

	"go.opentelemetry.io/otel/trace"
)

// traceHandler adds trace_id and span_id to a record when the record's context
// holds a recording span. A remote span context extracted from NATS headers is
// not recording, so records are unchanged while tracing is off.
type traceHandler struct{ slog.Handler }

func (handler traceHandler) Handle(ctx context.Context, record slog.Record) error {
	span := trace.SpanFromContext(ctx)
	if span.IsRecording() {
		spanContext := span.SpanContext()
		record = record.Clone()
		record.AddAttrs(
			slog.String("trace_id", spanContext.TraceID().String()),
			slog.String("span_id", spanContext.SpanID().String()),
		)
	}
	return handler.Handler.Handle(ctx, record)
}

func (handler traceHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	return traceHandler{handler.Handler.WithAttrs(attrs)}
}

func (handler traceHandler) WithGroup(name string) slog.Handler {
	return traceHandler{handler.Handler.WithGroup(name)}
}
