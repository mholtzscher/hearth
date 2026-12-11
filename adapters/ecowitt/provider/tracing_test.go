package ecowitt //nolint:testpackage // Tests the package's span boundaries through its runtime seams.

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// recordingTracer installs a recording TracerProvider for one test and returns
// its recorder.
func recordingTracer(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

// endedSpan returns the single ended span with the given name.
func endedSpan(t *testing.T, recorder *tracetest.SpanRecorder, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	var found sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != name {
			continue
		}
		if found != nil {
			t.Fatalf("multiple %q spans recorded", name)
		}
		found = span
	}
	if found == nil {
		t.Fatalf("no %q span recorded", name)
	}
	return found
}

// spanAttribute returns one span attribute value.
func spanAttribute(t *testing.T, span sdktrace.ReadOnlySpan, key string) attribute.Value {
	t.Helper()
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value
		}
	}
	t.Fatalf("span %q has no %q attribute", span.Name(), key)
	return attribute.Value{}
}

// TestConnectionSpanRecordsGenerationAndFixedFailure protects one MQTT
// generation per connect span: the generation number and the fixed failure code
// belong on the span, never a broker URL or error text.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectionSpanRecordsGenerationAndFixedFailure(t *testing.T) {
	recorder := recordingTracer(t)
	harness := newRuntimeHarness(t, nil)
	harness.dialer.dialErr = errors.New("sentinel connect failure")
	done := make(chan error, 1)
	go func() { done <- harness.coordinator.run() }()

	if err := harness.adapter.runConnection(harness.coordinator.ctx, harness.coordinator, 3); err == nil {
		t.Fatal("runConnection with a failing broker succeeded")
	}
	harness.coordinator.cancel()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("coordinator did not stop")
	}

	span := endedSpan(t, recorder, "adapter.connect")
	if generation := spanAttribute(t, span, "hearth.connection.generation").AsInt64(); generation != 3 {
		t.Fatalf("generation = %d, want 3", generation)
	}
	if errorType := spanAttribute(t, span, "error.type").AsString(); errorType != "upstream_connection_failed" {
		t.Fatalf("error.type = %q, want upstream_connection_failed", errorType)
	}
	if span.Status().Code != codes.Error {
		t.Fatalf("span status = %v, want an error", span.Status())
	}
}

// TestReportBatchSpanRecordsPushTrigger protects that one accepted report's
// Observation batch is one push-triggered poll span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestReportBatchSpanRecordsPushTrigger(t *testing.T) {
	recorder := recordingTracer(t)
	harness := newRuntimeHarness(t, nil)
	harness.establish(t)
	harness.deliver(t, fixtureTopic, fixtureReportMessage(t, 0), false)

	span := endedSpan(t, recorder, "adapter.poll")
	if trigger := spanAttribute(t, span, "hearth.poll.trigger").AsString(); trigger != "push" {
		t.Fatalf("hearth.poll.trigger = %q, want push", trigger)
	}
	if outcome := spanAttribute(t, span, "hearth.outcome").AsString(); outcome != "succeeded" {
		t.Fatalf("outcome = %q, want succeeded", outcome)
	}
	if span.Status().Code != codes.Unset {
		t.Fatalf("span status = %v, want unset", span.Status())
	}
}

// TestConnectionSpanRecordsShutdownCancellation protects shutdown
// classification: a connect cycle ended by the run context is cancelled, not a
// succeeded generation and not a failed one.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectionSpanRecordsShutdownCancellation(t *testing.T) {
	recorder := recordingTracer(t)
	harness := newRuntimeHarness(t, nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	if err := harness.adapter.runConnection(ctx, harness.coordinator, 1); !errors.Is(err, context.Canceled) {
		t.Fatalf("runConnection = %v, want cancellation", err)
	}

	span := endedSpan(t, recorder, "adapter.connect")
	if outcome := spanAttribute(t, span, "hearth.outcome").AsString(); outcome != "cancelled" {
		t.Fatalf("outcome = %q, want cancelled", outcome)
	}
	if span.Status().Code != codes.Unset {
		t.Fatalf("span status = %v, want unset", span.Status())
	}
	for _, attr := range span.Attributes() {
		if string(attr.Key) == "error.type" {
			t.Fatalf("cancelled connect recorded error.type %q", attr.Value.AsString())
		}
	}
}
