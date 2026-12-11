package adapter

import (
	"context"
	"slices"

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
		endCycleSucceeded(span)
		return
	}
	span.SetAttributes(attribute.String("hearth.outcome", "failed"), attribute.String("error.type", errorType))
	span.SetStatus(codes.Error, errorType)
	span.End()
}

// EndCycleModeled records a modeled failure and ends the span. errorType is
// required and must be a fixed code. A modeled failure is one the domain
// already represents, such as a provider rejection, a throttle, or an expired
// Command deadline: it records hearth.outcome "failed" and error.type without
// setting Error status, because the operator need not act on it. Error text is
// never recorded.
func EndCycleModeled(span trace.Span, errorType string) {
	span.SetAttributes(attribute.String("hearth.outcome", "failed"), attribute.String("error.type", errorType))
	span.End()
}

// FinishCycle ends the span like EndCycle, except that work whose context was
// canceled, such as at shutdown, records hearth.outcome "cancelled" instead of
// a failure: cancellation is not a fault. A failure whose errorType appears in
// modeled is a modeled failure and keeps no Error status, so a caller passes
// the expected provider codes, such as a throttle or a rejected credential.
func FinishCycle(ctx context.Context, span trace.Span, errorType string, modeled ...string) {
	if ctx.Err() != nil {
		endCycleCancelled(span)
		return
	}
	if errorType == "" {
		endCycleSucceeded(span)
		return
	}
	span.SetAttributes(attribute.String("hearth.outcome", "failed"), attribute.String("error.type", errorType))
	if !slices.Contains(modeled, errorType) {
		span.SetStatus(codes.Error, errorType)
	}
	span.End()
}

func endCycleSucceeded(span trace.Span) {
	span.SetAttributes(attribute.String("hearth.outcome", "succeeded"))
	span.End()
}

func endCycleCancelled(span trace.Span) {
	span.SetAttributes(attribute.String("hearth.outcome", "cancelled"))
	span.End()
}
