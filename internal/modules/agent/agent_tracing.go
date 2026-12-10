package agent

import (
	"context"
	"errors"
	"sync"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/metric"
	"go.opentelemetry.io/otel/metric/noop"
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
	outcome := attribute.String("hearth.outcome", "completed")
	switch {
	case err == nil:
		span.SetAttributes(outcome)
	case errors.As(err, &deadline):
		failSpan(span, "turn_deadline_exceeded")
		outcome = attribute.String("error.type", "turn_deadline_exceeded")
	case errors.Is(err, context.Canceled):
		outcome = attribute.String("hearth.outcome", "cancelled")
		span.SetAttributes(outcome)
	default:
		failSpan(span, "turn_failed")
		outcome = attribute.String("error.type", "turn_failed")
	}
	agentMetrics().turns.Add(context.Background(), 1, metric.WithAttributes(outcome))
	span.End()
}

// recordTokenUsage records one model response's token counts by type.
func recordTokenUsage(ctx context.Context, provider Provider, input, output int) {
	usage := agentMetrics().tokens
	providerName := attribute.String("gen_ai.provider.name", string(provider))
	usage.Record(ctx, int64(input),
		metric.WithAttributes(providerName, attribute.String("gen_ai.token.type", "input")))
	usage.Record(ctx, int64(output),
		metric.WithAttributes(providerName, attribute.String("gen_ai.token.type", "output")))
}

type agentInstruments struct {
	turns  metric.Int64Counter
	tokens metric.Int64Histogram
}

// agentMetrics builds the Agent's instruments once on the global
// MeterProvider; gen_ai.client.token.usage follows the GenAI convention.
//
//nolint:gochecknoglobals // Built once on the global MeterProvider, which is itself process-wide.
var agentMetrics = sync.OnceValue(func() agentInstruments {
	meter := otel.Meter(tracerName)
	instruments := agentInstruments{turns: noop.Int64Counter{}, tokens: noop.Int64Histogram{}}
	if turns, err := meter.Int64Counter(
		"hearth.agent.turns",
		metric.WithDescription(
			"Finished Agent turns by outcome or error.type.",
		),
		metric.WithUnit("{turn}"),
	); err == nil {
		instruments.turns = turns
	}
	if tokens, err := meter.Int64Histogram("gen_ai.client.token.usage",
		metric.WithDescription("Tokens per model response by type."), metric.WithUnit("{token}")); err == nil {
		instruments.tokens = tokens
	}
	return instruments
})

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
