package natswire

import (
	"context"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope for every NATS boundary span.
const tracerName = "github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"

// Span names passed to these helpers are fixed literals such as
// "nats.command.request", never subjects, because full subjects are not safe
// diagnostic data. Attributes follow the same rules as log fields: canonical
// IDs, fixed codes, and counts only.

// StartClientSpan starts a client span for an outgoing request and injects its
// context into headers. Use it for request/reply.
//
//nolint:spancheck // The caller ends the returned span.
func StartClientSpan(
	ctx context.Context, name string, headers natsgo.Header, attrs ...attribute.KeyValue,
) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(messagingAttributes("send", attrs)...),
	)
	InjectTrace(ctx, headers)
	return ctx, span
}

// StartProducerSpan starts a producer span for a JetStream publish and injects
// its context into headers.
//
//nolint:spancheck // The caller ends the returned span.
func StartProducerSpan(
	ctx context.Context, name string, headers natsgo.Header, attrs ...attribute.KeyValue,
) (context.Context, trace.Span) {
	ctx, span := tracer().Start(ctx, name,
		trace.WithSpanKind(trace.SpanKindProducer),
		trace.WithAttributes(messagingAttributes("publish", attrs)...),
	)
	InjectTrace(ctx, headers)
	return ctx, span
}

// StartServerSpan extracts the caller's context from headers and starts a
// server span as its child. Use it when handling a request that expects a
// reply, so the reply joins the caller's trace.
//
//nolint:spancheck // The caller ends the returned span.
func StartServerSpan(
	base context.Context, name string, headers natsgo.Header, attrs ...attribute.KeyValue,
) (context.Context, trace.Span) {
	return tracer().Start(ExtractTrace(base, headers), name,
		trace.WithSpanKind(trace.SpanKindServer),
		trace.WithAttributes(messagingAttributes("process", attrs)...),
	)
}

// StartConsumerSpan starts a consumer span as a new root trace with a span
// link to the producer context found in headers. Use it for every JetStream
// consumer, so each unit of work stays a short trace.
//
// While tracing is off the span is not recording, and the returned context
// carries the producer's remote span context instead, as ExtractTrace does.
// Work queued from that context, such as Device Fact outbox rows, keeps
// propagating the producer's trace headers either way.
func StartConsumerSpan(
	base context.Context, name string, headers natsgo.Header, attrs ...attribute.KeyValue,
) (context.Context, trace.Span) {
	producer := ExtractTrace(base, headers)
	options := []trace.SpanStartOption{
		trace.WithNewRoot(),
		trace.WithSpanKind(trace.SpanKindConsumer),
		trace.WithAttributes(messagingAttributes("process", attrs)...),
	}
	if link := trace.SpanContextFromContext(producer); link.IsValid() {
		options = append(options, trace.WithLinks(trace.Link{SpanContext: link}))
	}
	ctx, span := tracer().Start(base, name, options...)
	if !span.IsRecording() {
		return producer, span
	}
	return ctx, span
}

// EndSpan marks the span failed with errorCode when it is non-empty and ends
// it. The status carries only the fixed code, never error text.
func EndSpan(span trace.Span, errorCode string) {
	if errorCode != "" {
		span.SetAttributes(attribute.String("error.type", errorCode))
		span.SetStatus(codes.Error, errorCode)
	}
	span.End()
}

func tracer() trace.Tracer {
	return otel.Tracer(tracerName)
}

func messagingAttributes(operation string, attrs []attribute.KeyValue) []attribute.KeyValue {
	return append([]attribute.KeyValue{
		attribute.String("messaging.system", "nats"),
		attribute.String("messaging.operation.type", operation),
	}, attrs...)
}
