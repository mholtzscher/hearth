package automations

import (
	"context"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope for Automation spans.
const tracerName = "github.com/mholtzscher/hearth/internal/modules/automations"

// startRunSpan starts the span covering one Run's execution. A top-level Run
// starts a new trace linked to the span that admitted it, such as
// automations.device_fact.consume, so sampling admission traces never drops a
// Run.
//
//nolint:spancheck // The caller ends the returned span.
func startRunSpan(ctx context.Context, run Run) (context.Context, trace.Span) {
	options := []trace.SpanStartOption{trace.WithAttributes(
		attribute.String("hearth.automation.id", string(run.AutomationID)),
		attribute.String("hearth.automation.run.id", string(run.ID)),
	)}
	// A top-level Run outlives whatever admitted it, so it is its own trace,
	// linked to the admission span. A Sub-Automation Run stays inside its
	// parent Run's trace.
	if _, nested := ctx.Value(runSpanKey{}).(trace.Span); !nested {
		options = append(options, trace.WithNewRoot())
		if admission := trace.SpanContextFromContext(ctx); admission.IsValid() {
			options = append(options, trace.WithLinks(trace.Link{SpanContext: admission}))
		}
	}
	ctx, span := otel.Tracer(tracerName).Start(ctx, "automations.run", options...)
	return context.WithValue(ctx, runSpanKey{}, span), span
}

// runSpanKey marks a Run span in context, so a Sub-Automation Run stays inside
// its parent Run's trace instead of starting a linked root.
type runSpanKey struct{}

// startStepSpan starts the span covering one Step of a Run.
//
//nolint:spancheck // The caller ends the returned span.
func startStepSpan(ctx context.Context, step Step) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "automations.step", trace.WithAttributes(
		attribute.String("hearth.automation.step.id", string(step.ID)),
		attribute.String("hearth.automation.step.kind", string(StepBodyKind(step.Body))),
	))
}
