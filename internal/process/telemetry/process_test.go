package telemetry //nolint:testpackage // Exercises the executable helper against the environment.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
)

// This test protects the off-by-default contract: with telemetry off,
// StartProcess installs nothing, logs nothing, and still returns a stop func
// callers can defer.
func TestStartProcessLeavesTelemetryOff(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	stop, err := StartProcess(context.Background(), "hearthd", logger)
	if err != nil {
		t.Fatalf("StartProcess() error = %v", err)
	}
	if stop == nil {
		t.Fatal("StartProcess() returned no stop func")
	}
	stop()
	if output.Len() != 0 {
		t.Fatalf("log = %s, want no records while telemetry is off", output.String())
	}
}

// This test protects the failure contract: a configuration the SDK cannot use
// logs one process failure with fixed fields and returns the sentinel error,
// so every executable reports the same diagnosis without repeating it.
func TestStartProcessReportsFailure(t *testing.T) {
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	// A malformed resource attribute makes the SDK reject the resource after
	// the exporters are built, failing Start on an environment setting.
	t.Setenv("OTEL_RESOURCE_ATTRIBUTES", "malformed")
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	stop, err := StartProcess(context.Background(), "hearthd", logger)
	if !errors.Is(err, ErrStart) {
		t.Fatalf("StartProcess() error = %v, want ErrStart", err)
	}
	if stop != nil {
		t.Fatal("StartProcess() returned a stop func after a failure")
	}
	record := output.String()
	for _, want := range []string{
		`"level":"ERROR"`,
		`"event":"process.failed"`,
		`"stage":"telemetry"`,
		`"error_code":"telemetry_invalid"`,
	} {
		if !strings.Contains(record, want) {
			t.Fatalf("log = %s, want %s", record, want)
		}
	}
}
