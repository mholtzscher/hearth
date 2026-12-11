package devices //nolint:testpackage // Tests exercise the package-private completion counter.

import (
	"context"
	"testing"
	"time"

	sdkmetric "go.opentelemetry.io/otel/sdk/metric"

	"github.com/mholtzscher/hearth/internal/process/telemetry/telemetrytest"
)

// installCommandCompletionMeter installs a manual reader and resets the lazy
// counter so the test observes the data point the hook wrote.
func installCommandCompletionMeter(t *testing.T) *sdkmetric.ManualReader {
	t.Helper()
	reader := telemetrytest.InstallMeter(t)
	commandCounter.Reset()
	t.Cleanup(commandCounter.Reset)
	return reader
}

// This test protects the one completion-event owner: the Info event is built
// from the committed record and the same report increments hearth.commands
// with the domain's status and failure code.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestCommandCompletedReportsEventAndCounter(t *testing.T) {
	reader := installCommandCompletionMeter(t)
	sink := &telemetrytest.Sink{}
	requestedAt := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	completedAt := requestedAt.Add(1500 * time.Millisecond)
	failureCode := CommandFailureOutcomeTimeout

	NewCommandCompleted(sink.Logger())(context.Background(), CommandRecord{
		ID: commandTestID, EntityID: commandTestEntityID, Status: CommandStatusOutcomeTimeout,
		RequestedAt: requestedAt, CompletedAt: &completedAt, FailureCode: &failureCode,
	})

	records := sink.Records(t)
	if len(records) != 1 {
		t.Fatalf("completion records = %d, want 1", len(records))
	}
	record := records[0]
	if record["level"] != "INFO" || record["message"] != "command completed" ||
		record["event"] != "command.completed" {
		t.Fatalf("completion record = %#v", record)
	}
	if record["command_id"] != string(commandTestID) || record["entity_id"] != string(commandTestEntityID) ||
		record["status"] != string(CommandStatusOutcomeTimeout) ||
		record["failure_code"] != string(failureCode) {
		t.Fatalf("completion fields = %#v", record)
	}
	if record["duration_ms"] != float64(1500) {
		t.Fatalf("duration_ms = %#v, want 1500", record["duration_ms"])
	}

	points := telemetrytest.CounterPoints(t, reader, "hearth.commands")
	if len(points) != 1 || points[0].Value != 1 {
		t.Fatalf("hearth.commands points = %#v, want one point of 1", points)
	}
	if got := telemetrytest.AttributeString(
		points[0].Attributes,
		"hearth.status",
	); got != string(
		CommandStatusOutcomeTimeout,
	) {
		t.Fatalf("hearth.status = %q", got)
	}
	if got := telemetrytest.AttributeString(points[0].Attributes, "hearth.failure_code"); got != string(failureCode) {
		t.Fatalf("hearth.failure_code = %q", got)
	}
}

// This test protects absent-field honesty: a dispatched success carries no
// failure code in the event or the counter.
//
//nolint:paralleltest // Replaces the process-wide MeterProvider.
func TestCommandCompletedOmitsAbsentFailureCode(t *testing.T) {
	reader := installCommandCompletionMeter(t)
	sink := &telemetrytest.Sink{}
	requestedAt := time.Date(2026, 12, 11, 9, 0, 0, 0, time.UTC)
	completedAt := requestedAt.Add(250 * time.Millisecond)

	NewCommandCompleted(sink.Logger())(context.Background(), CommandRecord{
		ID: commandTestID, EntityID: commandTestEntityID, Status: CommandStatusDispatched,
		RequestedAt: requestedAt, CompletedAt: &completedAt,
	})

	records := sink.Records(t)
	if len(records) != 1 {
		t.Fatalf("completion records = %d, want 1", len(records))
	}
	if _, ok := records[0]["failure_code"]; ok {
		t.Fatalf("completion event carries an absent failure_code: %#v", records[0])
	}
	if records[0]["duration_ms"] != float64(250) {
		t.Fatalf("duration_ms = %#v, want 250", records[0]["duration_ms"])
	}

	points := telemetrytest.CounterPoints(t, reader, "hearth.commands")
	if len(points) != 1 || points[0].Value != 1 {
		t.Fatalf("hearth.commands points = %#v, want one point of 1", points)
	}
	if telemetrytest.HasAttribute(points[0].Attributes, "hearth.failure_code") {
		t.Fatalf("counter carries an absent failure_code: %#v", points[0].Attributes.ToSlice())
	}
}
