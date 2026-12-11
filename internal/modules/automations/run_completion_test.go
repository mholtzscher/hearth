package automations //nolint:testpackage // Tests the package completion hook and its counter.

import (
	"bytes"
	"context"
	"encoding/json"
	"log/slog"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	nooptrace "go.opentelemetry.io/otel/trace/noop"
)

// This test protects the completion contract: one committed Run produces one
// automation.run_completed record and one counter point, both carrying the
// domain's own status and failure code.
//
//nolint:paralleltest // Installs process-wide Tracer and Meter providers.
func TestNewRunCompletedLogsAndCountsCommittedRun(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	otel.SetTracerProvider(nooptrace.NewTracerProvider())
	ResetRunCounter()
	t.Cleanup(func() {
		ResetRunCounter()
		otel.SetMeterProvider(noopmetric.NewMeterProvider())
		otel.SetTracerProvider(nooptrace.NewTracerProvider())
	})

	var output bytes.Buffer
	completed := NewRunCompleted(slog.New(slog.NewJSONHandler(&output, nil)))
	started := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	completed(context.Background(), Run{
		ID:           "arn_018f9c1e-0000-7000-8000-000000000001",
		AutomationID: "aut_018f9c1e-0000-7000-8000-000000000002",
		Cause: InvocationCause{
			ParentRunID: RunID("arn_018f9c1e-0000-7000-8000-000000000003"),
		},
		StartedAt: started,
		State: CompletedRun{
			CompletedAt: started.Add(1500 * time.Millisecond),
			Outcome:     FailedRun{FailureCode: "command_rejected"},
		},
	})

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("completion record is not JSON: %v\n%s", err, output.String())
	}
	wantStrings := map[string]string{
		"event":         "automation.run_completed",
		"run_id":        "arn_018f9c1e-0000-7000-8000-000000000001",
		"automation_id": "aut_018f9c1e-0000-7000-8000-000000000002",
		"parent_run_id": "arn_018f9c1e-0000-7000-8000-000000000003",
		"status":        string(RunFailed),
		"failure_code":  "command_rejected",
	}
	for field, want := range wantStrings {
		if got, _ := record[field].(string); got != want {
			t.Fatalf("%s = %#v, want %q (record = %#v)", field, record[field], want, record)
		}
	}
	if record["level"] != "INFO" {
		t.Fatalf("level = %#v, want INFO", record["level"])
	}
	if duration, _ := record["duration_ms"].(float64); duration != 1500 {
		t.Fatalf("duration_ms = %#v, want 1500", record["duration_ms"])
	}

	points := collectRunCounterPoints(t, reader)
	if len(points) != 1 || points[0].value != 1 {
		t.Fatalf("run counter points = %#v, want one point of 1", points)
	}
	assertPointAttribute(t, points[0].attrs, "hearth.status", string(RunFailed))
	assertPointAttribute(t, points[0].attrs, "hearth.failure_code", "command_rejected")
}

// A successful Run omits both the failure code and the Sub-Automation parent.
//
//nolint:paralleltest // Installs a process-wide Meter provider.
func TestNewRunCompletedOmitsAbsentFields(t *testing.T) {
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	ResetRunCounter()
	t.Cleanup(func() {
		ResetRunCounter()
		otel.SetMeterProvider(noopmetric.NewMeterProvider())
	})

	var output bytes.Buffer
	completed := NewRunCompleted(slog.New(slog.NewJSONHandler(&output, nil)))
	started := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	completed(context.Background(), Run{
		ID:           "arn_018f9c1e-0000-7000-8000-000000000011",
		AutomationID: "aut_018f9c1e-0000-7000-8000-000000000012",
		StartedAt:    started,
		State: CompletedRun{
			CompletedAt: started.Add(250 * time.Millisecond),
			Outcome:     SucceededRun{},
		},
	})

	var record map[string]any
	if err := json.Unmarshal(output.Bytes(), &record); err != nil {
		t.Fatalf("completion record is not JSON: %v\n%s", err, output.String())
	}
	for _, absent := range []string{"failure_code", "parent_run_id"} {
		if _, present := record[absent]; present {
			t.Fatalf("%s should be absent: %#v", absent, record)
		}
	}
	if record["status"] != string(RunSucceeded) {
		t.Fatalf("status = %#v, want succeeded", record["status"])
	}
	points := collectRunCounterPoints(t, reader)
	if len(points) != 1 {
		t.Fatalf("run counter points = %#v, want one", points)
	}
	assertPointAttribute(t, points[0].attrs, "hearth.status", string(RunSucceeded))
	if _, present := points[0].attrs.Value(attribute.Key("hearth.failure_code")); present {
		t.Fatalf("counter carries a failure code for success: %v", points[0].attrs)
	}
}

func TestDiscardRunCompletedIgnoresRuns(t *testing.T) {
	t.Parallel()
	DiscardRunCompleted(context.Background(), Run{})
}

type collectedRunPoint struct {
	value int64
	attrs attribute.Set
}

func collectRunCounterPoints(t *testing.T, reader *sdkmetric.ManualReader) []collectedRunPoint {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	for _, scope := range data.ScopeMetrics {
		for _, metric := range scope.Metrics {
			if metric.Name != "hearth.automation.runs" {
				continue
			}
			sum, ok := metric.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("hearth.automation.runs data = %T, want Sum[int64]", metric.Data)
			}
			points := make([]collectedRunPoint, 0, len(sum.DataPoints))
			for _, point := range sum.DataPoints {
				points = append(points, collectedRunPoint{value: point.Value, attrs: point.Attributes})
			}
			return points
		}
	}
	return nil
}

func assertPointAttribute(t *testing.T, attrs attribute.Set, key, want string) {
	t.Helper()
	got, ok := attrs.Value(attribute.Key(key))
	if !ok || got.AsString() != want {
		t.Fatalf("%s = %v, want %q (attributes = %v)", key, got.AsString(), want, attrs)
	}
}
