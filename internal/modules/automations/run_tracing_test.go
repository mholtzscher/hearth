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
