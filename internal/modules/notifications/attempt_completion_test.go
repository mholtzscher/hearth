package notifications //nolint:testpackage // Tests reset the package-private counter after installing a MeterProvider.

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry/telemetrytest"
)

// This test protects the Notification completion contract: the hook builds its
// event and counter only from the committed Attempt record, keeps the domain's
// outcome as status with reason_code, and emits duration_ms.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestAttemptCompletedEmitsCommittedOutcome(t *testing.T) {
	reader := telemetrytest.InstallMeter(t)
	notificationAttemptCounter.Reset()
	t.Cleanup(notificationAttemptCounter.Reset)

	sink := &telemetrytest.Sink{}
	hook := NewAttemptCompleted(sink.Logger())
	start := time.Date(2026, 12, 11, 12, 0, 0, 0, time.UTC)
	completed := start.Add(1500 * time.Millisecond)
	hook(context.Background(), Attempt{
		ID:          "ntf_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		StartedAt:   start,
		CompletedAt: &completed,
		Outcome:     Unknown,
		ReasonCode:  "transport_error",
	})
	accepted := start.Add(2 * time.Second)
	hook(context.Background(), Attempt{
		ID:          "ntf_01890f47-7a6b-7c4d-8e9f-0123456789ac",
		StartedAt:   start,
		CompletedAt: &accepted,
		Outcome:     Accepted,
	})

	records := sink.Records(t)
	if len(records) != 2 {
		t.Fatalf("log records = %d, want 2", len(records))
	}
	failed := records[0]
	if failed["event"] != "notification.attempt_completed" ||
		failed["attempt_id"] != "ntf_01890f47-7a6b-7c4d-8e9f-0123456789ab" ||
		failed["status"] != "unknown" || failed["reason_code"] != "transport_error" ||
		failed["duration_ms"] != float64(1500) {
		t.Fatalf("failed record = %v", failed)
	}
	succeeded := records[1]
	if succeeded["status"] != "accepted" || succeeded["duration_ms"] != float64(2000) {
		t.Fatalf("accepted record = %v", succeeded)
	}
	if _, present := succeeded["reason_code"]; present {
		t.Fatalf("accepted attempt recorded a reason_code: %v", succeeded)
	}

	points := telemetrytest.CounterPoints(t, reader, "hearth.notification.attempts")
	failedPoint, ok := telemetrytest.FindCounterPoint(points, "unknown", "reason_code", "transport_error")
	if !ok || failedPoint.Value != 1 {
		t.Fatalf("failed counter points = %v", points)
	}
	acceptedPoint, ok := telemetrytest.FindCounterPoint(points, "accepted", "reason_code", "")
	if !ok || acceptedPoint.Value != 1 ||
		telemetrytest.HasAttribute(acceptedPoint.Attributes, "hearth.reason_code") {
		t.Fatalf("accepted counter points = %v", points)
	}
}
