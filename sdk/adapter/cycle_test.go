package adapter //nolint:testpackage // Tests the exported cycle helpers against a recording provider.

import (
	"context"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// This test protects Adapter-initiated work spans: success records an outcome,
// a fault records its fixed code and fails the span, and a modeled failure
// records its fixed code without failing the span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCycleRecordsOutcome(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one: other tests here expect non-recording spans
	// that carry the incoming span context.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	_, succeeded := StartCycle(context.Background(), "adapter.poll")
	EndCycle(succeeded, "")
	_, failed := StartCycle(context.Background(), "adapter.connect")
	EndCycle(failed, "connect_refused")
	_, modeled := StartCycle(context.Background(), "adapter.command.write")
	EndCycleModeled(modeled, "command_deadline")

	spans := recorder.Ended()
	if len(spans) != 3 {
		t.Fatalf("ended spans = %d, want 3", len(spans))
	}
	success := attributesOf(spans[0])
	if success["hearth.outcome"].AsString() != "succeeded" || spans[0].Status().Code != codes.Unset {
		t.Fatalf("success span = %v, attributes = %v", spans[0].Status(), success)
	}
	if _, recorded := success["error.type"]; recorded {
		t.Fatal("successful cycle recorded error.type")
	}
	failure := attributesOf(spans[1])
	if failure["hearth.outcome"].AsString() != "failed" ||
		failure["error.type"].AsString() != "connect_refused" ||
		spans[1].Status().Code != codes.Error || spans[1].Status().Description != "connect_refused" {
		t.Fatalf("failure span = %v, attributes = %v", spans[1].Status(), failure)
	}
	modeledAttributes := attributesOf(spans[2])
	if modeledAttributes["hearth.outcome"].AsString() != "failed" ||
		modeledAttributes["error.type"].AsString() != "command_deadline" ||
		spans[2].Status().Code != codes.Unset {
		t.Fatalf("modeled span = %v, attributes = %v", spans[2].Status(), modeledAttributes)
	}
}

// This test protects FinishCycle's modeled code list: only a listed code keeps
// the span's status unset, and any other code stays a fault.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestFinishCycleClassifiesModeledCodes(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	for _, test := range []struct {
		name     string
		code     string
		modeled  []string
		wantCode codes.Code
	}{
		{name: "fault", code: "connect_refused", wantCode: codes.Error},
		{name: "listed modeled code", code: "provider_throttled",
			modeled: []string{"provider_throttled", "provider_authentication"}, wantCode: codes.Unset},
		{name: "unlisted code is a fault", code: "connect_refused",
			modeled: []string{"provider_throttled"}, wantCode: codes.Error},
	} {
		_, span := StartCycle(context.Background(), "adapter.poll")
		FinishCycle(context.Background(), span, test.code, test.modeled...)
		spans := recorder.Ended()
		ended := spans[len(spans)-1]
		attributes := attributesOf(ended)
		if attributes["hearth.outcome"].AsString() != "failed" ||
			attributes["error.type"].AsString() != test.code || ended.Status().Code != test.wantCode {
			t.Fatalf("%s: span = %v, attributes = %v", test.name, ended.Status(), attributes)
		}
	}
}

// This test protects cancellation classification: a cycle whose context ended
// is cancelled, not succeeded or failed, and that takes precedence over a
// modeled code.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCycleRecordsCancellation(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one: other tests here expect non-recording spans
	// that carry the incoming span context.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, finished := StartCycle(ctx, "adapter.poll")
	FinishCycle(ctx, finished, "provider_throttled", "provider_throttled")

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("ended spans = %d, want 1", len(spans))
	}
	attributes := attributesOf(spans[0])
	if attributes["hearth.outcome"].AsString() != "cancelled" || spans[0].Status().Code != codes.Unset {
		t.Fatalf("cancelled span = %v, attributes = %v", spans[0].Status(), attributes)
	}
	if _, recorded := attributes["error.type"]; recorded {
		t.Fatal("cancelled cycle recorded error.type")
	}
}

func attributesOf(span sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	attributes := make(map[attribute.Key]attribute.Value, len(span.Attributes()))
	for _, entry := range span.Attributes() {
		attributes[entry.Key] = entry.Value
	}
	return attributes
}
