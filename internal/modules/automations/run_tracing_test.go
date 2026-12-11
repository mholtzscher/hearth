package automations //nolint:testpackage // Tests the package-private Run span helpers.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	nooptrace "go.opentelemetry.io/otel/trace/noop"
)

// This test protects the timing-span rule: Run and Step spans carry canonical
// IDs and the Step kind only, with no outcome, failure code, or status.
//
//nolint:paralleltest // Installs a process-wide TracerProvider.
func TestRunAndStepSpansCarryIDsOnly(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(nooptrace.NewTracerProvider()) })

	runContext, runSpan := startRunSpan(context.Background(), Run{ID: "arn_test", AutomationID: "aut_test"})
	_, stepSpan := startStepSpan(runContext, Step{ID: "step", Body: CommandStep{}})
	stepSpan.End()
	runSpan.End()

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("spans = %d, want a Run span and a Step span", len(spans))
	}
	for _, span := range spans {
		attrs := map[attribute.Key]string{}
		for _, attr := range span.Attributes() {
			attrs[attr.Key] = attr.Value.String()
		}
		if _, present := attrs["hearth.outcome"]; present {
			t.Fatalf("%s carries hearth.outcome: %v", span.Name(), attrs)
		}
		if _, present := attrs["error.type"]; present {
			t.Fatalf("%s carries error.type: %v", span.Name(), attrs)
		}
		if span.Status().Code != codes.Unset {
			t.Fatalf("%s status = %v, want Unset", span.Name(), span.Status())
		}
	}
	step := spans[0]
	if step.Name() != "automations.step" ||
		attrValue(step, "hearth.automation.step.id") != "step" ||
		attrValue(step, "hearth.automation.step.kind") != string(StepKindCommand) {
		t.Fatalf("Step span = %s %v", step.Name(), step.Attributes())
	}
	run := spans[1]
	if run.Name() != "automations.run" ||
		attrValue(run, "hearth.automation.run.id") != "arn_test" ||
		attrValue(run, "hearth.automation.id") != "aut_test" {
		t.Fatalf("Run span = %s %v", run.Name(), run.Attributes())
	}
}

func attrValue(span sdktrace.ReadOnlySpan, key attribute.Key) string {
	for _, attr := range span.Attributes() {
		if attr.Key == key {
			return attr.Value.String()
		}
	}
	return ""
}

// This test protects Run traces: a top-level Run starts its own trace linked
// to the admitting span, so sampling admission traces never drops it, while a
// Sub-Automation Run stays inside its parent Run's trace.
//
//nolint:paralleltest // Installs a process-wide TracerProvider.
func TestTopLevelRunIsLinkedRootAndNestedRunIsChild(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	t.Cleanup(func() { otel.SetTracerProvider(nooptrace.NewTracerProvider()) })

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
