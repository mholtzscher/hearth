package agent

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"
)

// tracerName is the instrumentation scope for Agent spans. Spans carry
// canonical IDs, the provider, tool names, token counts, and fixed codes only,
// never message content, tool arguments, or provider error text.
const tracerName = "github.com/mholtzscher/hearth/internal/modules/agent"

// startTurnSpan starts the span covering one admitted turn, from the
// conversation queue to the final reply.
//
//nolint:spancheck // The caller ends the returned span.
func startTurnSpan(ctx context.Context) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.turn")
}

// recordTurnConversation adds the conversation ID to the turn span once the
// conversation is known to exist, so raw request path text never reaches it.
func recordTurnConversation(ctx context.Context, conversationID string) {
	trace.SpanFromContext(ctx).SetAttributes(attribute.String("hearth.agent.conversation.id", conversationID))
}

// endTurnSpan records the turn outcome as a fixed code and ends the span.
func endTurnSpan(span trace.Span, err error) {
	var deadline turnDeadlineError
	switch {
	case err == nil:
		span.SetAttributes(attribute.String("hearth.outcome", "completed"))
	case errors.As(err, &deadline):
		failSpan(span, "turn_deadline_exceeded")
	case errors.Is(err, context.Canceled):
		span.SetAttributes(attribute.String("hearth.outcome", "cancelled"))
	default:
		failSpan(span, "turn_failed")
	}
	span.End()
}

// startModelSpan starts the span covering one provider model call.
//
//nolint:spancheck // The caller ends the returned span.
func startModelSpan(ctx context.Context, provider Provider) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.model.generate",
		trace.WithSpanKind(trace.SpanKindClient),
		trace.WithAttributes(attribute.String("gen_ai.provider.name", string(provider))),
	)
}

// startToolSpan starts the span covering one bridged MCP tool call.
//
//nolint:spancheck // The caller ends the returned span.
func startToolSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.tool", trace.WithAttributes(
		attribute.String("gen_ai.tool.name", name),
	))
}

func failSpan(span trace.Span, code string) {
	span.SetAttributes(attribute.String("error.type", code))
	span.SetStatus(codes.Error, code)
}
