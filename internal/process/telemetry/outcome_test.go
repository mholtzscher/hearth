package telemetry_test

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/process/telemetry"
	"github.com/mholtzscher/hearth/internal/process/telemetry/telemetrytest"
)

// This test protects the one completion report shape: the Info event carries the
// domain's IDs, status, code, and duration, and the same call adds one counter
// point with only status and code attributes.
//
//nolint:paralleltest // Installs a process-wide MeterProvider.
func TestReportOutcomeWritesEventAndCounter(t *testing.T) {
	reader := telemetrytest.InstallMeter(t)
	counter := telemetry.NewOutcomeCounter("hearth.test.outcomes", "Test outcomes by status.", "{outcome}")
	sink := &telemetrytest.Sink{}
	elapsed := 1500 * time.Millisecond

	telemetry.ReportOutcome(context.Background(), sink.Logger(), telemetry.Outcome{
		Event:    "test.completed",
		Message:  "test completed",
		Attrs:    []slog.Attr{slog.String("test_id", "tst_1")},
		Status:   "failed",
		CodeKey:  "failure_code",
		Code:     "boom",
		Duration: &elapsed,
		Counter:  counter,
	})

	records := sink.Records(t)
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	record := records[0]
	if record["level"] != "INFO" || record["message"] != "test completed" ||
		record["event"] != "test.completed" || record["status"] != "failed" ||
		record["test_id"] != "tst_1" || record["failure_code"] != "boom" ||
		record["duration_ms"] != float64(1500) {
		t.Fatalf("record = %#v", record)
	}

	points := telemetrytest.CounterPoints(t, reader, "hearth.test.outcomes")
	if len(points) != 1 || points[0].Value != 1 {
		t.Fatalf("counter points = %#v, want one point of 1", points)
	}
	if got := telemetrytest.AttributeString(points[0].Attributes, "hearth.status"); got != "failed" {
		t.Fatalf("hearth.status = %q, want failed", got)
	}
	if got := telemetrytest.AttributeString(points[0].Attributes, "hearth.failure_code"); got != "boom" {
		t.Fatalf("hearth.failure_code = %q, want boom", got)
	}
}

// A non-terminal record reports nothing, and an absent code stays absent from
// both outputs.
//
//nolint:paralleltest // Installs a process-wide MeterProvider.
func TestReportOutcomeOmitsNonTerminalAndAbsentFields(t *testing.T) {
	reader := telemetrytest.InstallMeter(t)
	counter := telemetry.NewOutcomeCounter("hearth.test.outcomes", "Test outcomes by status.", "{outcome}")
	sink := &telemetrytest.Sink{}

	telemetry.ReportOutcome(context.Background(), sink.Logger(), telemetry.Outcome{
		Event: "test.completed", Message: "test completed", Status: "", Counter: counter,
	})
	if records := sink.Records(t); len(records) != 0 {
		t.Fatalf("non-terminal record reported: %#v", records)
	}
	if points := telemetrytest.CounterPoints(t, reader, "hearth.test.outcomes"); len(points) != 0 {
		t.Fatalf("non-terminal record counted: %#v", points)
	}

	elapsed := 250 * time.Millisecond
	telemetry.ReportOutcome(context.Background(), sink.Logger(), telemetry.Outcome{
		Event: "test.completed", Message: "test completed", Status: "succeeded",
		CodeKey: "reason_code", Duration: &elapsed, Counter: counter,
	})
	records := sink.Records(t)
	if len(records) != 1 {
		t.Fatalf("records = %d, want 1", len(records))
	}
	if _, present := records[0]["reason_code"]; present {
		t.Fatalf("absent reason_code was reported: %#v", records[0])
	}
	points := telemetrytest.CounterPoints(t, reader, "hearth.test.outcomes")
	if len(points) != 1 {
		t.Fatalf("counter points = %#v, want one", points)
	}
	if telemetrytest.HasAttribute(points[0].Attributes, "hearth.reason_code") {
		t.Fatalf("counter carries an absent reason_code: %#v", points[0].Attributes)
	}
}

// A nil logger falls back to the process default tagged with the module's
// component, so a committed outcome is never silently dropped or panicked.
//
//nolint:paralleltest // Replaces the process-wide default logger.
func TestOutcomeLoggerDefaultsWithComponent(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	telemetry.OutcomeLogger(nil, "devices").Info("synthetic")
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("default logger record is not JSON: %v\n%s", err, output.String())
	}
	if record["component"] != "devices" || record["msg"] != "synthetic" {
		t.Fatalf("record = %#v", record)
	}
}

// This test protects the one collector: it reports each collected record after
// Report is called and diagnoses a skipped row at Error with a fixed code
// instead of letting mapping failures veto the committed write.
//
//nolint:paralleltest // Replaces the process-wide default logger.
func TestChangedReportsRecordsAndDiagnosesSkippedRows(t *testing.T) {
	var output bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&output, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	var reported []string
	changed := telemetry.Changed[string]{}
	changed.Add("cmd_1")
	changed.Skip(telemetry.Skipped{
		Event: "command.completed",
		Attrs: []slog.Attr{slog.String("command_id", "cmd_2")},
	})
	changed.Report(context.Background(), "devices", func(_ context.Context, value string) {
		reported = append(reported, value)
	})

	if len(reported) != 1 || reported[0] != "cmd_1" {
		t.Fatalf("reported = %#v, want the collected record only", reported)
	}
	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("skipped record is not JSON: %v\n%s", err, output.String())
	}
	if record["level"] != "ERROR" || record["event"] != "completion.report_skipped" ||
		record["error_code"] != "completion_report_skipped" ||
		record["outcome_event"] != "command.completed" || record["command_id"] != "cmd_2" {
		t.Fatalf("skipped record = %#v", record)
	}
}
