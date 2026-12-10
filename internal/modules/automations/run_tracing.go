package automations

import (
	"context"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope for Automation spans.
const tracerName = "github.com/mholtzscher/hearth/internal/modules/automations"

// startRunSpan starts the span covering one Run's execution. A Run admitted
// from a Device Fact inherits the consumer span through its worker context, so
// the Run appears under automations.device_fact.consume.
//
//nolint:spancheck // The caller ends the returned span.
func startRunSpan(ctx context.Context, run Run) (context.Context, trace.Span) {
	ctx, span := otel.Tracer(tracerName).Start(ctx, "automations.run", trace.WithAttributes(
		attribute.String("hearth.automation.id", string(run.AutomationID)),
		attribute.String("hearth.automation.run.id", string(run.ID)),
	))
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

// recordRunOutcome counts a terminal Run and adds its status to the Run span
// carried by ctx. A nested Sub-Automation Run carries its own span.
func recordRunOutcome(ctx context.Context, outcome RunOutcome) {
	status := string(RunOutcomeStatus(outcome))
	runCounter().Add(context.Background(), 1, metric.WithAttributes(attribute.String("hearth.outcome", status)))
	if span, ok := ctx.Value(runSpanKey{}).(trace.Span); ok {
		span.SetAttributes(attribute.String("hearth.outcome", status))
	}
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
