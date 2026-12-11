package telemetry //nolint:testpackage // Tests install the provider around an in-memory exporter.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"strings"
	"sync"
	"testing"
	"testing/synctest"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	nooplog "go.opentelemetry.io/otel/log/noop"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
	"go.opentelemetry.io/otel/propagation"
	sdklog "go.opentelemetry.io/otel/sdk/log"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	semconv "go.opentelemetry.io/otel/semconv/v1.43.0"
	nooptrace "go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/process/logging"
)

// These tests replace process-wide OpenTelemetry state, so none run in parallel.

// resetGlobals installs no-op providers after a test. The OTel global delegate
// binds to the first real provider once and keeps recording through it, so
// restoring a captured provider cannot detach it; installing no-ops instead
// leaves later tests unrecorded.
func resetGlobals(t *testing.T) {
	t.Helper()
	t.Cleanup(func() {
		otel.SetTracerProvider(nooptrace.NewTracerProvider())
		otel.SetLoggerProvider(nooplog.NewLoggerProvider())
		otel.SetMeterProvider(noopmetric.NewMeterProvider())
		otel.SetTextMapPropagator(propagation.NewCompositeTextMapPropagator())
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
			resetGlobals(t)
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
			resetGlobals(t)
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
			resetGlobals(t)
			t.Setenv("OTEL_SERVICE_NAME", test.override)
			exporter := &retainingExporter{}
			shutdown, err := install(
				context.Background(),
				"hearth-adapter-august",
				slog.Default(),
				exporters{traces: exporter},
			)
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

// This test protects backend-down visibility: the first SDK error logs at
// Warn without its text, which can carry the endpoint URL, and repeated
// failures do not repeat the Warn.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider and error handler.
func TestInstallWarnsOnceOnSDKErrorsWithoutText(t *testing.T) {
	resetGlobals(t)
	var output bytes.Buffer
	logger := slog.New(slog.NewJSONHandler(&output, nil))
	shutdown, err := install(
		context.Background(),
		"hearthd",
		logger,
		exporters{traces: tracetest.NewInMemoryExporter()},
	)
	if err != nil {
		t.Fatalf("install() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	otel.Handle(errors.New("post http://secret-host:4318/v1/traces: refused"))
	otel.Handle(errors.New("post http://secret-host:4318/v1/traces: refused"))
	record := output.String()
	if strings.Count(record, `"event":"telemetry.export_failed"`) != 1 || !strings.Contains(record, `"level":"WARN"`) {
		t.Fatalf("log = %s, want one Warn telemetry.export_failed record", record)
	}
	if strings.Contains(record, "secret-host") {
		t.Fatalf("log leaked the error text: %s", record)
	}
}

// This test protects failure summaries: continuing failures are counted and
// reported once per interval, so a dead pipeline stays visible.
func TestFailureReporterSummarizesContinuingFailures(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const interval = 10 * time.Millisecond
		var output lockedBuffer
		reporter := newFailureReporter(slog.New(slog.NewJSONHandler(&output, nil)), interval)
		reporter.Handle(errors.New("first"))
		reporter.Handle(errors.New("second"))
		// synctest.Sleep advances the bubble clock one interval and waits for
		// the summary goroutine to settle, so the ticker logs before Close.
		synctest.Sleep(interval)
		reporter.Close()
		if !strings.Contains(output.String(), `"failures":2`) {
			t.Fatalf("log = %s, want a summary counting 2 failures", output.String())
		}
	})
}

// lockedBuffer serializes writes from the summary goroutine and reads from the test.
type lockedBuffer struct {
	mu     sync.Mutex
	buffer bytes.Buffer
}

func (b *lockedBuffer) Write(p []byte) (int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.Write(p)
}

func (b *lockedBuffer) String() string {
	b.mu.Lock()
	defer b.mu.Unlock()
	return b.buffer.String()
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
	resetGlobals(t)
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

// recordAttribute returns an exported record's string value for key, or "".
func recordAttribute(record sdklog.Record, key attribute.Key) string {
	value := ""
	record.WalkAttributes(func(attr attribute.KeyValue) bool {
		if attr.Key == key {
			value = attr.Value.AsString()
			return false
		}
		return true
	})
	return value
}

// This test protects log export: the application logger exports the records
// it writes to stderr, at the stderr level, carrying the span's trace context
// and the event as an attribute rather than an exported event name.
//
//nolint:paralleltest // Replaces the process-wide providers.
func TestInstallExportsApplicationLogsWithTraceContext(t *testing.T) {
	resetGlobals(t)
	logs := &retainingLogExporter{}
	shutdown, err := install(
		context.Background(),
		"hearthd",
		slog.New(slog.DiscardHandler),
		exporters{traces: &retainingExporter{}, logs: logs},
	)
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
	logger.WarnContext(ctx, "telemetry export failing", slog.String("event", "telemetry.export_failed"))
	span.End()
	if shutdownErr := shutdown(context.Background()); shutdownErr != nil {
		t.Fatalf("shutdown() error = %v", shutdownErr)
	}
	if len(logs.records) != 1 {
		t.Fatalf("exported %d records, want 1 (Info only, telemetry diagnostics stay on stderr)", len(logs.records))
	}
	record := logs.records[0]
	if record.EventName() != "" {
		t.Fatalf("exported event name = %q, want none; queries use LogAttributes['event']", record.EventName())
	}
	if event := recordAttribute(record, "event"); event != "probe.recorded" {
		t.Fatalf("exported event attribute = %q, want probe.recorded", event)
	}
	if !strings.Contains(stderr.String(), "telemetry.export_failed") {
		t.Fatal("telemetry diagnostics must still reach stderr")
	}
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
	resetGlobals(t)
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

// retainingMetricExporter keeps exported metric names for assertions.
type retainingMetricExporter struct {
	mu    sync.Mutex
	names map[string]bool
}

func (*retainingMetricExporter) Temporality(kind sdkmetric.InstrumentKind) metricdata.Temporality {
	return sdkmetric.DefaultTemporalitySelector(kind)
}

func (*retainingMetricExporter) Aggregation(kind sdkmetric.InstrumentKind) sdkmetric.Aggregation {
	return sdkmetric.DefaultAggregationSelector(kind)
}

func (exporter *retainingMetricExporter) Export(_ context.Context, data *metricdata.ResourceMetrics) error {
	exporter.mu.Lock()
	defer exporter.mu.Unlock()
	if exporter.names == nil {
		exporter.names = map[string]bool{}
	}
	for _, scope := range data.ScopeMetrics {
		for _, m := range scope.Metrics {
			exporter.names[m.Name] = true
		}
	}
	return nil
}

func (*retainingMetricExporter) ForceFlush(context.Context) error { return nil }
func (*retainingMetricExporter) Shutdown(context.Context) error   { return nil }

// This test protects the metrics pipeline: an installed MeterProvider exports
// Go runtime metrics and counts SDK failures, so backlog, memory, and a dead
// pipeline have a time series.
//
//nolint:paralleltest // Replaces the process-wide providers.
func TestInstallExportsRuntimeAndFailureMetrics(t *testing.T) {
	resetGlobals(t)
	metrics := &retainingMetricExporter{}
	shutdown, err := install(context.Background(), "hearthd", slog.New(slog.DiscardHandler),
		exporters{traces: &retainingExporter{}, metrics: metrics})
	if err != nil {
		t.Fatalf("install() error = %v", err)
	}
	otel.Handle(errors.New("export refused"))
	if shutdownErr := shutdown(context.Background()); shutdownErr != nil {
		t.Fatalf("shutdown() error = %v", shutdownErr)
	}
	for _, name := range []string{"hearth.telemetry.export.failures", "go.goroutine.count"} {
		if !metrics.names[name] {
			t.Errorf("metric %q was not exported; got %v", name, metrics.names)
		}
	}
}

// This test protects the metrics opt-out: OTEL_METRICS_EXPORTER=none keeps
// traces on and leaves the global MeterProvider untouched.
func TestStartSkipsMetricsWhenMetricsExporterIsNone(t *testing.T) {
	resetGlobals(t)
	t.Setenv("OTEL_EXPORTER_OTLP_TRACES_ENDPOINT", "")
	t.Setenv("OTEL_SDK_DISABLED", "")
	t.Setenv("OTEL_EXPORTER_OTLP_ENDPOINT", "http://127.0.0.1:1")
	t.Setenv("OTEL_LOGS_EXPORTER", "none")
	t.Setenv("OTEL_METRICS_EXPORTER", "none")
	before := otel.GetMeterProvider()
	shutdown, err := Start(context.Background(), "hearthd", slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatalf("Start() error = %v", err)
	}
	defer func() { _ = shutdown(context.Background()) }()
	if otel.GetMeterProvider() != before {
		t.Fatal("Start() installed a MeterProvider with OTEL_METRICS_EXPORTER=none")
	}
}
