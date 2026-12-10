package adapter //nolint:testpackage // Tests the exported cycle helpers against a recording provider.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// This test protects Adapter-initiated work spans: success records an
// outcome, and a failure records only its fixed code and fails the span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCycleRecordsOutcome(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one: other tests here expect non-recording spans
	// that carry the incoming span context.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	_, ok := StartCycle(context.Background(), "adapter.poll")
	EndCycle(ok, "")
	_, failed := StartCycle(context.Background(), "adapter.connect")
	EndCycle(failed, "connect_refused")

	spans := recorder.Ended()
	if spans[0].Status().Code != codes.Unset || spans[1].Status().Code != codes.Error ||
		spans[1].Status().Description != "connect_refused" {
		t.Fatalf("statuses = %v, %v", spans[0].Status(), spans[1].Status())
	}
}
