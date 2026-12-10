package automations //nolint:testpackage // Tests the package-private Run span helpers.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
)

// This test protects Run outcome attribution: a terminal outcome recorded from
// inside a Step, as Command failures are, belongs on the Run span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestRunOutcomeRecordedFromStepLandsOnRunSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	runContext, runSpan := startRunSpan(context.Background(), Run{ID: "arn_test", AutomationID: "aut_test"})
	stepContext, stepSpan := startStepSpan(runContext, Step{ID: "step", Body: CommandStep{}})
	recordRunOutcome(stepContext, FailedRun{FailureCode: "command_rejected"})
	stepSpan.End()
	runSpan.End()

	for _, span := range recorder.Ended() {
		var outcome string
		for _, attr := range span.Attributes() {
			if attr.Key == "hearth.outcome" {
				outcome = attr.Value.String()
			}
		}
		switch span.Name() {
		case "automations.run":
			if outcome != string(RunOutcomeStatus(FailedRun{})) {
				t.Fatalf("Run span outcome = %q, want failed", outcome)
			}
		case "automations.step":
			if outcome != "" {
				t.Fatalf("Step span outcome = %q, want none", outcome)
			}
		}
	}
}

// This test protects Run traces: a top-level Run starts its own trace linked
// to the admitting span, so sampling admission traces never drops it, while a
// Sub-Automation Run stays inside its parent Run's trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestTopLevelRunIsLinkedRootAndNestedRunIsChild(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	previous := otel.GetTracerProvider()
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(previous) })

	admissionCtx, admission := provider.Tracer("test").Start(context.Background(), "automations.device_fact.consume")
	runCtx, run := startRunSpan(admissionCtx, Run{ID: "arn_parent", AutomationID: "aut_parent"})
	_, child := startRunSpan(runCtx, Run{ID: "arn_child", AutomationID: "aut_child"})
	child.End()
	run.End()
	admission.End()

	spans := recorder.Ended()
	childSpan, runSpan := spans[0], spans[1]
	if runSpan.Parent().IsValid() || runSpan.SpanContext().TraceID() == admission.SpanContext().TraceID() {
		t.Fatal("top-level Run joined the admission trace, want a new root")
	}
	if links := runSpan.Links(); len(links) != 1 || links[0].SpanContext.SpanID() != admission.SpanContext().SpanID() {
		t.Fatalf("Run links = %v, want one link to the admission span", links)
	}
	if childSpan.Parent().SpanID() != runSpan.SpanContext().SpanID() {
		t.Fatal("Sub-Automation Run is not a child of its parent Run")
	}
}
