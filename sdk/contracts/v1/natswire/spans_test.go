package natswire //nolint:testpackage // Tests exercise package-private tracing integration behavior.

import (
	"context"
	"testing"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"
)

// installRecorder makes a recording provider global for one test. The span
// helpers use the global provider, so these tests do not run in parallel.
func installRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the previous provider cannot detach a delegate already bound to
	// the global, so install a no-op one instead.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

// This test protects request/reply tracing: the handler's server span must be
// a child of the caller's client span, so one Command is one trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestServerSpanContinuesClientTrace(t *testing.T) {
	recorder := installRecorder(t)
	headers := make(natsgo.Header)
	_, client := StartClientSpan(context.Background(), "nats.command.request", headers)
	_, server := StartServerSpan(context.Background(), "adapter.command.handle", headers)
	EndSpan(server, "")
	EndSpan(client, "")
	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("recorded %d spans, want 2", len(spans))
	}
	handled, requested := spans[0], spans[1]
	if handled.Parent().SpanID() != requested.SpanContext().SpanID() ||
		handled.SpanContext().TraceID() != requested.SpanContext().TraceID() {
		t.Fatal("server span is not a child of the client span")
	}
	if handled.SpanKind() != trace.SpanKindServer || requested.SpanKind() != trace.SpanKindClient {
		t.Fatalf("kinds = %v, %v; want server, client", handled.SpanKind(), requested.SpanKind())
	}
}

// This test protects short traces across JetStream: a consumer starts a new
// root trace and links back to the producer instead of joining its trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConsumerSpanStartsLinkedRoot(t *testing.T) {
	recorder := installRecorder(t)
	headers := make(natsgo.Header)
	_, producer := StartProducerSpan(context.Background(), "adapter.observation.publish", headers)
	EndSpan(producer, "")
	_, consumer := StartConsumerSpan(context.Background(), "devices.observation.ingest", headers)
	EndSpan(consumer, "")
	spans := recorder.Ended()
	published, consumed := spans[0], spans[1]
	if consumed.Parent().IsValid() {
		t.Fatal("consumer span has a parent, want a new root")
	}
	if consumed.SpanContext().TraceID() == published.SpanContext().TraceID() {
		t.Fatal("consumer span joined the producer trace")
	}
	links := consumed.Links()
	if len(links) != 1 || links[0].SpanContext.SpanID() != published.SpanContext().SpanID() {
		t.Fatalf("links = %v, want one link to the producer span", links)
	}
}

// This test protects existing propagation while tracing is off: work queued
// from a consumer context, such as Device Fact outbox rows, must still carry
// the producer's trace headers.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConsumerContextKeepsProducerTraceWhenTracingIsOff(t *testing.T) {
	otel.SetTracerProvider(noop.NewTracerProvider())
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	producer := trace.NewSpanContext(trace.SpanContextConfig{
		TraceID: trace.TraceID{9}, SpanID: trace.SpanID{8}, TraceFlags: trace.FlagsSampled,
	})
	inbound := make(natsgo.Header)
	InjectTrace(trace.ContextWithSpanContext(context.Background(), producer), inbound)
	ctx, span := StartConsumerSpan(context.Background(), "devices.observation.ingest", inbound)
	EndSpan(span, "")
	outbound := make(natsgo.Header)
	InjectTrace(ctx, outbound)
	if outbound.Get("traceparent") != inbound.Get("traceparent") {
		t.Fatalf("traceparent = %q, want the producer's %q", outbound.Get("traceparent"), inbound.Get("traceparent"))
	}
}

// This test protects span safety: a failure records only the fixed code.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestEndSpanRecordsOnlyTheFixedCode(t *testing.T) {
	recorder := installRecorder(t)
	_, span := StartClientSpan(context.Background(), "nats.command.request", make(natsgo.Header))
	EndSpan(span, "request_timeout")
	ended := recorder.Ended()[0]
	if ended.Status().Code != codes.Error || ended.Status().Description != "request_timeout" {
		t.Fatalf("status = %+v, want error request_timeout", ended.Status())
	}
}
