package nats //nolint:testpackage // Tests exercise package-private NATS message handling.

import (
	"context"
	"errors"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// Core cannot place a report whose JetStream metadata it cannot read: without a
// stream sequence and receive time the shared prologue must drop the message
// without acknowledging it, so the stream redelivers it, and must log the
// consumer's own failure class rather than the invalid-input class.
func TestOpenConsumerMessageDropsUnreadableMetadata(t *testing.T) {
	t.Parallel()
	logs, logger := newTestLogSink()
	message := &ackOrderingTestMessage{metadataErr: errors.New("metadata unavailable")}

	if _, ok := openConsumerMessage(context.Background(), message, logger, observationClass()); ok {
		t.Fatal("unreadable metadata was accepted")
	}
	if message.ackCount() != 0 {
		t.Fatal("unreadable metadata was acknowledged")
	}
	failures := logEvents(logs.records(t), "observation.processing_failed")
	if len(failures) != 1 {
		t.Fatalf("observation.processing_failed events = %d, want 1:\n%s", len(failures), logs.output())
	}
	record := failures[0]
	if record["level"] != "ERROR" || record["stage"] != "metadata" ||
		record["error_code"] != "metadata_unavailable" {
		t.Fatalf("metadata failure record = %#v", record)
	}
	if invalid := logEvents(logs.records(t), "observation.invalid"); len(invalid) != 0 {
		t.Fatalf("observation.invalid events = %d, want 0:\n%s", len(invalid), logs.output())
	}
}

// A readable message keeps the whole prologue result: the trace extracted from
// headers, the stream metadata, and a rejection closure that acknowledges the
// wire-invalid report and records it under the consumer's invalid-input class.
func TestOpenConsumerMessageCarriesTraceAndRejectsInvalidInput(t *testing.T) {
	t.Parallel()
	logs, logger := newTestLogSink()
	// The fake message already carries headers with an injected trace.
	message := newAckOrderingTestMessage(t, []byte(`{"value":true}`), testSecondObservationID, nil)
	storedAt := time.Date(2026, 1, 2, 3, 4, 5, 123456789, time.UTC)
	message.metadata.Timestamp = storedAt

	opened, ok := openConsumerMessage(context.Background(), message, logger, observationClass())
	if !ok {
		t.Fatal("readable metadata was rejected")
	}
	defer opened.span.End()
	producer := trace.SpanContextFromContext(testTraceContext(t))
	if got := trace.SpanContextFromContext(opened.operation); !got.Equal(producer) {
		t.Fatalf("non-recording operation context = %v, want producer %v", got, producer)
	}
	if !opened.metadata.Timestamp.Equal(storedAt) {
		t.Fatalf("stream timestamp = %v, want %v", opened.metadata.Timestamp, storedAt)
	}
	opened.reject("observation_route_failed", testSecondObservationID)
	if message.ackCount() != 1 {
		t.Fatalf("wire-invalid report ack count = %d, want 1", message.ackCount())
	}
	invalid := logEvents(logs.records(t), "observation.invalid")
	if len(invalid) != 1 {
		t.Fatalf("observation.invalid events = %d, want 1:\n%s", len(invalid), logs.output())
	}
	if invalid[0]["level"] != "WARN" || invalid[0]["error_code"] != "observation_route_failed" ||
		invalid[0]["observation_id"] != testSecondObservationID {
		t.Fatalf("invalid record = %#v", invalid[0])
	}
}

func TestOpenConsumerMessageRecordsNewRootLinkedToProducer(t *testing.T) {
	t.Setenv("OTEL_TRACES_SAMPLER", "always_on")
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	message := newAckOrderingTestMessage(t, []byte(`{"value":true}`), testSecondObservationID, nil)
	opened, ok := openConsumerMessage(t.Context(), message, discardLogger(), observationClass())
	if !ok {
		t.Fatal("readable metadata was rejected")
	}
	opened.span.End()
	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("recorded spans = %d, want 1", len(spans))
	}
	span := spans[0]
	producer := trace.SpanContextFromContext(testTraceContext(t))
	if span.Parent().IsValid() || span.SpanContext().TraceID() == producer.TraceID() ||
		!trace.SpanContextFromContext(opened.operation).Equal(span.SpanContext()) {
		t.Fatalf("expected a new consumer root on the operation: %v, parent %v", span.SpanContext(), span.Parent())
	}
	if links := span.Links(); len(links) != 1 || !links[0].SpanContext.Equal(producer) {
		t.Fatalf("consumer links = %v, want producer %v", links, producer)
	}
}
