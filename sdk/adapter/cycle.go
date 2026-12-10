package adapter

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// cycleTracerName is the instrumentation scope for Adapter-initiated work.
const cycleTracerName = "github.com/mholtzscher/hearth/sdk/adapter"

// StartCycle starts a span for one unit of Adapter-initiated work, such as a
// poll ("adapter.poll"), a connection generation ("adapter.connect"), a
// reconciliation ("adapter.reconcile"), or an upstream Command write
// ("adapter.command.write"). Pass the returned context to the Session calls
// the work makes, such as PublishObservation, SetHealth, and Register, so they
// join one trace. Name must be a fixed literal; attributes follow the same
// rules as log fields: canonical IDs, fixed codes, and counts only.
//
//nolint:spancheck // The caller ends the returned span with EndCycle.
func StartCycle(ctx context.Context, name string, attrs ...attribute.KeyValue) (context.Context, trace.Span) {
	return otel.Tracer(cycleTracerName).Start(ctx, name, trace.WithAttributes(attrs...))
}

// EndCycle records the work's outcome and ends its span. An empty errorType
// records success; otherwise errorType, a fixed code such as
// "connect_refused", sets error.type and fails the span. Error text is never
// recorded.
func EndCycle(span trace.Span, errorType string) {
	if errorType == "" {
		span.SetAttributes(attribute.String("hearth.outcome", "succeeded"))
		span.End()
		return
	}
	span.SetAttributes(attribute.String("hearth.outcome", "failed"), attribute.String("error.type", errorType))
	span.SetStatus(codes.Error, errorType)
	span.End()
}

// FinishCycle ends the span like EndCycle, except that work whose context was
// canceled, such as at shutdown, records hearth.outcome "cancelled" instead of
// a failure: cancellation is not a fault.
func FinishCycle(ctx context.Context, span trace.Span, errorType string) {
	if ctx.Err() != nil {
		span.SetAttributes(attribute.String("hearth.outcome", "cancelled"))
		span.End()
		return
	}
	EndCycle(span, errorType)
}
