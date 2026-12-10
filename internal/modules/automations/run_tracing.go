package automations

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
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

// runSpanKey carries the Run span past Step spans, so terminal outcomes
// recorded from inside a Step still land on the Run.
type runSpanKey struct{}

// startStepSpan starts the span covering one Step of a Run.
//
//nolint:spancheck // The caller ends the returned span.
func startStepSpan(ctx context.Context, step Step) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "automations.step", trace.WithAttributes(
		attribute.String("hearth.automation.step.id", string(step.ID)),
		attribute.String("hearth.automation.step.kind", string(stepKindOf(step.Body))),
	))
}

// recordRunOutcome counts a terminal Run and adds its status and failure code
// to the Run span carried by ctx and, when the outcome is recorded inside a
// Step, to that Step's span. A nested Sub-Automation Run carries its own span.
// A failure code sets error.type; only an executor fault fails the spans,
// because a failed Command or branch is a modeled outcome.
func recordRunOutcome(ctx context.Context, outcome RunOutcome) {
	status := string(RunOutcomeStatus(outcome))
	runCounter().Add(context.Background(), 1, metric.WithAttributes(attribute.String("hearth.outcome", status)))
	attrs := []attribute.KeyValue{attribute.String("hearth.outcome", status)}
	code := RunOutcomeFailureCode(outcome)
	if code != nil {
		attrs = append(attrs, attribute.String("error.type", *code))
	}
	mark := func(span trace.Span) {
		span.SetAttributes(attrs...)
		if code != nil && *code == FailureExecutorFault {
			span.SetStatus(codes.Error, FailureExecutorFault)
		}
	}
	run, ok := ctx.Value(runSpanKey{}).(trace.Span)
	if ok {
		mark(run)
	}
	if step := trace.SpanFromContext(ctx); !ok || !step.SpanContext().Equal(run.SpanContext()) {
		mark(step)
	}
}

// endStepSpan records whether the Run continued past a Step and ends its span.
func endStepSpan(span trace.Span, continued bool) {
	span.SetAttributes(attribute.Bool("hearth.automation.step.continued", continued))
	span.End()
}

// runCounter counts terminal Runs by outcome. The instrument is built once on
// the global MeterProvider.
//
//nolint:gochecknoglobals // Built once on the global MeterProvider, which is itself process-wide.
var runCounter = sync.OnceValue(func() metric.Int64Counter {
	counter, err := otel.Meter(tracerName).Int64Counter("hearth.automation.runs",
		metric.WithDescription("Terminal Automation Runs by outcome."), metric.WithUnit("{run}"))
	if err != nil {
		return noop.Int64Counter{}
	}
	return counter
})

func stepKindOf(body StepBody) StepKind {
	switch body.(type) {
	case CommandStep:
		return StepKindCommand
	case NotificationStep:
		return StepKindNotification
	case FunctionStep:
		return StepKindFunction
	case SubAutomationStep:
		return StepKindSubAutomation
	case IfStep:
		return StepKindIf
	case ChooseStep:
		return StepKindChoose
	case DelayStep:
		return StepKindDelay
	case SetVariablesStep:
		return StepKindSetVariables
	case ReadStateStep:
		return StepKindReadState
	default:
		return "unknown"
	}
}
