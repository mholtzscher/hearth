package telemetry //nolint:testpackage // Tests install the provider around an in-memory exporter.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"

	"github.com/mholtzscher/hearth/internal/process/logging"
)

// These tests replace process-wide OpenTelemetry state, so none run in parallel.

func restoreGlobals(t *testing.T) {
	t.Helper()
	provider := otel.GetTracerProvider()
	propagator := otel.GetTextMapPropagator()
	logProvider := otel.GetLoggerProvider()
	t.Cleanup(func() {
		if otel.GetLoggerProvider() != logProvider {
			otel.SetLoggerProvider(logProvider)
		}
		if otel.GetTracerProvider() != provider {
			otel.SetTracerProvider(provider)
		}
		if otel.GetTextMapPropagator() != propagator {
			otel.SetTextMapPropagator(propagator)
		}
		otel.SetErrorHandler(otel.ErrorHandlerFunc(func(error) {}))
	})
}

// This test protects the off-by-default contract: without an endpoint, or with
// the SDK disabled, Start must leave the global provider untouched so local
// runs and tests pay nothing.
func TestStartLeavesGlobalsWhenTracingIsOff(t *testing.T) {
	tests := []struct {
		name string
		env  map[string]string
	}{
		{name: "no endpoint", env: map[string]string{}},
		{name: "blank endpoint", env: map[string]string{"OTEL_EXPORTER_OTLP_ENDPOINT": "  "}},
		{name: "sdk disabled", env: map[string]string{
			"OTEL_EXPORTER_OTLP_ENDPOINT": "http://127.0.0.1:4318", "OTEL_SDK_DISABLED": "true",
		}},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			restoreGlobals(t)
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
			t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
			t.Setenv("OTEL_SDK_DISABLED", "")
			t.Setenv("OTEL_LOGS_EXPORTER", "")
			for key, value := range test.env {
				t.Setenv(key, value)
			}
			before := otel.GetTracerProvider()
			beforeLogs := otel.GetLoggerProvider()
			shutdown, err := Start(context.Background(), "hearthd", slog.Default())
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			if otel.GetTracerProvider() != before || otel.GetLoggerProvider() != beforeLogs {
				t.Fatal("Start() replaced a global provider while telemetry is off")
			}
			if shutdownErr := shutdown(context.Background()); shutdownErr != nil {
				t.Fatalf("no-op shutdown error = %v", shutdownErr)
			}
		})
	}
}

// This test protects the enabled path: an endpoint installs an SDK provider.
func TestStartInstallsProviderWhenEndpointIsSet(t *testing.T) {
	for _, key := range []string{"OTEL_EXPORTER_OTLP_ENDPOINT", "OTEL_EXPORTER_OTLP_TRACES_ENDPOINT"} {
		t.Run(key, func(t *testing.T) {
			restoreGlobals(t)
			t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "")
			t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
			t.Setenv("OTEL_SDK_DISABLED", "")
			t.Setenv(key, "http://127.0.0.1:1")
			shutdown, err := Start(context.Background(), "hearthd", slog.Default())
			if err != nil {
				t.Fatalf("Start() error = %v", err)
			}
			defer func() { _ = shutdown(context.Background()) }()
			if _, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider); !ok {
				t.Fatalf("global provider = %T, want *sdktrace.TracerProvider", otel.GetTracerProvider())
			}
		})
	}
}

// retainingExporter keeps exported spans after Shutdown, which
// tracetest.InMemoryExporter clears.
type retainingExporter struct{ spans []sdktrace.ReadOnlySpan }

func (exporter *retainingExporter) ExportSpans(_ context.Context, spans []sdktrace.ReadOnlySpan) error {
	exporter.spans = append(exporter.spans, spans...)
	return nil
}

func (*retainingExporter) Shutdown(context.Context) error { return nil }

// This test protects service identity in the backend: service.name defaults to the
// binary name and OTEL_SERVICE_NAME overrides it.
func TestInstallSetsServiceName(t *testing.T) {
	tests := []struct {
		name     string
		override string
		want     string
	}{
		{name: "binary name by default", want: "hearth-adapter-august"},
		{name: "environment override", override: "august-test", want: "august-test"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			restoreGlobals(t)
			t.Setenv("OTEL_SERVICE_NAME", test.override)
			exporter := &retainingExporter{}
			shutdown, err := install(context.Background(), "hearth-adapter-august", slog.Default(), exporter, nil)
			if err != nil {
				t.Fatalf("install() error = %v", err)
			}
			_, span := otel.Tracer("test").Start(context.Background(), "probe")
			span.End()
			if shutdownErr := shutdown(context.Background()); shutdownErr != nil {
				t.Fatalf("shutdown() error = %v", shutdownErr)
			}
			spans := exporter.spans
			if len(spans) != 1 {
				t.Fatalf("exported %d spans, want 1", len(spans))
			}
			attrs := attribute.NewSet(spans[0].Resource().Attributes()...)
			got, _ := attrs.Value(semconv.ServiceNameKey)
			if got.AsString() != test.want {
				t.Fatalf("service.name = %q, want %q", got.AsString(), test.want)
			}
			if id, ok := attrs.Value(semconv.ServiceInstanceIDKey); !ok || id.AsString() == "" {
				t.Fatal("service.instance.id is missing")
			}
		})
	}
}

// This test protects log safety: SDK error text can carry the endpoint URL, so
// only the fixed event and code may reach the log, and only at Debug.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider and error handler.
func TestInstallLogsSDKErrorsAtDebugWithoutText(t *testing.T) {
	restoreGlobals(t)
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, &slog.HandlerOptions{Level: slog.LevelDebug}))
	shutdown, err := install(context.Background(), "hearthd", logger, tracetest.NewInMemoryExporter(), nil)
	if err != nil {
		t.Fatalf("install() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	otel.Handle(errors.New("post http://secret-host:4318/v1/traces: refused"))
	record := output.String()
	if !strings.Contains(record, `"event":"telemetry.export_failed"`) || !strings.Contains(record, `"level":"DEBUG"`) {
		t.Fatalf("log = %s, want a Debug telemetry.export_failed record", record)
	}
	if strings.Contains(record, "secret-host") {
		t.Fatalf("log leaked the error text: %s", record)
	}
}

// This test protects exit behavior: a failed final flush is reported with a
// fixed code instead of being lost or blocking exit.
func TestFlushReportsFailure(t *testing.T) {
	t.Parallel()
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	Flush(logger, func(context.Context) error { return errors.New("flush refused") })
	if !strings.Contains(output.String(), `"event":"telemetry.flush_failed"`) {
		t.Fatalf("log = %s, want telemetry.flush_failed", output.String())
	}
	if strings.Contains(output.String(), "refused") {
		t.Fatalf("log leaked the error text: %s", output.String())
	}
}

// This test protects exit latency: with an unreachable collector, the final
// flush gives up within its bound instead of holding the process open.
func TestFlushIsBoundedWhenCollectorIsUnreachable(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	shutdown, err := Start(context.Background(), "hearthd", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	_, span := otel.Tracer("test").Start(context.Background(), "probe")
	span.End()
	started := time.Now()
	Flush(slog.New(slog.DiscardHandler), shutdown)
	if elapsed := time.Since(started); elapsed > flushTimeout+time.Second {
		t.Fatalf("Flush took %s, want at most %s", elapsed, flushTimeout+time.Second)
	}
}

// retainingLogExporter keeps exported log records for assertions.
type retainingLogExporter struct{ records []sdklog.Record }

func (exporter *retainingLogExporter) Export(_ context.Context, records []sdklog.Record) error {
	for _, record := range records {
		exporter.records = append(exporter.records, record.Clone())
	}
	return nil
}

func (*retainingLogExporter) Shutdown(context.Context) error   { return nil }
func (*retainingLogExporter) ForceFlush(context.Context) error { return nil }

// This test protects log export: the application logger exports the records
// it writes to stderr, at the stderr level, carrying the span's trace context.
//
//nolint:paralleltest // Replaces the process-wide providers.
func TestInstallExportsApplicationLogsWithTraceContext(t *testing.T) {
	restoreGlobals(t)
	logs := &retainingLogExporter{}
	shutdown, err := install(context.Background(), "hearthd", slog.New(slog.DiscardHandler), &retainingExporter{}, logs)
	if err != nil {
		t.Fatalf("install() error = %v", err)
	}
	var stderr bytes.Buffer
	logger, err := logging.NewApplicationLogger(&stderr, "hearthd", logging.LogOptions{Format: "json"})
	if err != nil {
		t.Fatal(err)
	}
	ctx, span := otel.Tracer("test").Start(context.Background(), "probe")
	logger.InfoContext(ctx, "probe recorded", slog.String("event", "probe.recorded"))
	logger.DebugContext(ctx, "below the stderr level")
	span.End()
	if shutdownErr := shutdown(context.Background()); shutdownErr != nil {
		t.Fatalf("shutdown() error = %v", shutdownErr)
	}
	if len(logs.records) != 1 {
		t.Fatalf("exported %d records, want 1 (Info only)", len(logs.records))
	}
	record := logs.records[0]
	if record.Body().AsString() != "probe recorded" || record.TraceID() != span.SpanContext().TraceID() {
		t.Fatalf("exported body %q trace %s, want probe recorded with trace %s",
			record.Body().AsString(), record.TraceID(), span.SpanContext().TraceID())
	}
	if !strings.Contains(stderr.String(), "probe recorded") {
		t.Fatalf("stderr = %q, want the same record", stderr.String())
	}
}

// This test protects the log opt-out: OTEL_LOGS_EXPORTER=none keeps traces on
// and leaves the global LoggerProvider untouched.
func TestStartSkipsLogsWhenLogsExporterIsNone(t *testing.T) {
	restoreGlobals(t)
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	before := otel.GetLoggerProvider()
	shutdown, err := Start(context.Background(), "hearthd", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	if _, ok := otel.GetTracerProvider().(*sdktrace.TracerProvider); !ok {
		t.Fatal("traces were not installed")
	}
	if otel.GetLoggerProvider() != before {
		t.Fatal("Start() installed a LoggerProvider with OTEL_LOGS_EXPORTER=none")
	}
}
