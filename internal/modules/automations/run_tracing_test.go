package automations //nolint:testpackage // Tests the package-private Run span helpers.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// This test protects Run outcome attribution: a terminal outcome recorded from
// inside a Step, as Command failures are, lands on the Run span and on the
// Step that ended the Run, with its failure code and no Error status, because
// a failed Command is a modeled outcome.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestRunOutcomeRecordedFromStepLandsOnRunSpan(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once set,
	// so install a no-op one: other tests here expect non-recording spans that
	// carry the incoming span context.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	runContext, runSpan := startRunSpan(context.Background(), Run{ID: "arn_test", AutomationID: "aut_test"})
	stepContext, stepSpan := startStepSpan(runContext, Step{ID: "step", Body: CommandStep{}})
	recordRunOutcome(stepContext, FailedRun{FailureCode: "command_rejected"})
	endStepSpan(stepSpan, false)
	runSpan.End()

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("recorded %d spans, want the Run and its ending Step", len(spans))
	}
	seen := map[string]bool{}
	for _, span := range spans {
		seen[span.Name()] = true
		attrs := map[attribute.Key]string{}
		for _, attr := range span.Attributes() {
			attrs[attr.Key] = attr.Value.String()
		}
		if attrs["hearth.outcome"] != string(RunOutcomeStatus(FailedRun{})) ||
			attrs["error.type"] != "command_rejected" || span.Status().Code != codes.Unset {
			t.Fatalf(
				"%s attrs = %v, status = %v; want failed command_rejected, Unset",
				span.Name(),
				attrs,
				span.Status(),
			)
		}
		if span.Name() == "automations.step" && attrs["hearth.automation.step.continued"] != "false" {
			t.Fatalf("Step continued = %q, want false", attrs["hearth.automation.step.continued"])
		}
	}
	if !seen["automations.run"] || !seen["automations.step"] {
		t.Fatalf("recorded spans = %v, want the Run and its ending Step", seen)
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
	otel.SetTracerProvider(provider)
	// Restoring the original global delegate cannot detach a provider once set,
	// so install a no-op one: other tests here expect non-recording spans that
	// carry the incoming span context.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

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
