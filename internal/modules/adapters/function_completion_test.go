package adapters //nolint:testpackage // Tests reset the package-private counter after installing a MeterProvider.

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry/telemetrytest"
)

// This test protects the Function completion contract: the hook builds its
// event and counter only from the committed Invocation record, keeps the
// domain's status and reason_code, and emits duration_ms.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestInvocationCompletedEmitsCommittedOutcome(t *testing.T) {
	reader := telemetrytest.InstallMeter(t)
	functionInvocationCounter.Reset()
	t.Cleanup(functionInvocationCounter.Reset)

	sink := &telemetrytest.Sink{}
	hook := NewInvocationCompleted(sink.Logger())
	start := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	hook(context.Background(), Invocation{
		ID:        "afi_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		StartedAt: start,
		Completion: &Completion{
			At:       start.Add(1500 * time.Millisecond),
			Evidence: Failed{ReasonCode: "adapter_busy"},
		},
	})
	hook(context.Background(), Invocation{
		ID:        "afi_01890f47-7a6b-7c4d-8e9f-0123456789ac",
		StartedAt: start,
		Completion: &Completion{
			At:       start.Add(2 * time.Second),
			Evidence: Succeeded{},
		},
	})

	records := sink.Records(t)
	if len(records) != 2 {
		t.Fatalf("log records = %d, want 2", len(records))
	}
	failed := records[0]
	if failed["event"] != "function.invocation_completed" ||
		failed["invocation_id"] != "afi_01890f47-7a6b-7c4d-8e9f-0123456789ab" ||
		failed["status"] != "failed" || failed["reason_code"] != "adapter_busy" ||
		failed["duration_ms"] != float64(1500) {
		t.Fatalf("failed record = %v", failed)
	}
	succeeded := records[1]
	if succeeded["status"] != "succeeded" || succeeded["duration_ms"] != float64(2000) {
		t.Fatalf("succeeded record = %v", succeeded)
	}
	if _, present := succeeded["reason_code"]; present {
		t.Fatalf("success recorded a reason_code: %v", succeeded)
	}

	points := telemetrytest.CounterPoints(t, reader, "hearth.function.invocations")
	failedPoint, ok := telemetrytest.FindCounterPoint(points, "failed", "reason_code", "adapter_busy")
	if !ok || failedPoint.Value != 1 {
		t.Fatalf("failed counter points = %v", points)
	}
	succeededPoint, ok := telemetrytest.FindCounterPoint(points, "succeeded", "reason_code", "")
	if !ok || succeededPoint.Value != 1 ||
		telemetrytest.HasAttribute(succeededPoint.Attributes, "hearth.reason_code") {
		t.Fatalf("succeeded counter points = %v", points)
	}
}
