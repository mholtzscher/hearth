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

// endTurnSpan records the turn outcome and, on failure, its fixed code on the
// span and the turn counter, then ends the span. A turn the service cancelled
// on its own deadline or failed unexpectedly also fails the span; a caller or
// shutdown cancellation the service classified as its own is expected and does
// not. A provider, tool, or bridge error that merely wraps [context.Canceled]
// is still a failure, because a cancellation error alone does not establish who
// owned it.
func endTurnSpan(span trace.Span, err error) {
	var deadline turnDeadlineError
	var cancellation turnCancellationError
	outcome, errorType := "completed", ""
	switch {
	case err == nil:
	case errors.As(err, &deadline):
		outcome, errorType = "failed", "turn_deadline_exceeded"
	case errors.As(err, &cancellation):
		outcome = "cancelled"
	default:
		outcome, errorType = "failed", "turn_failed"
	}
	attributes := []attribute.KeyValue{attribute.String("hearth.outcome", outcome)}
	if errorType != "" {
		attributes = append(attributes, attribute.String("error.type", errorType))
		span.SetStatus(codes.Error, errorType)
	}
	span.SetAttributes(attributes...)
	agentMetrics().turns.Add(context.Background(), 1, metric.WithAttributes(attributes...))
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
var agentMetrics = sync.OnceValue(newAgentMetrics)

func newAgentMetrics() agentInstruments {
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

// startToolSpan starts the span covering one tool call, native or bridged
// from MCP.
//
//nolint:spancheck // The caller ends the returned span.
func startToolSpan(ctx context.Context, name string) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.tool", trace.WithAttributes(
		attribute.String("gen_ai.tool.name", name),
	))
}

// endToolSpan records a tool call's outcome and ends its span. A modeled
// failure, such as an unknown ID, is an answer the model can act on, so it
// sets error.type without failing the span.
func endToolSpan(span trace.Span, err error, modeledFailure bool) {
	switch {
	case err != nil:
		failSpan(span, "tool_call_failed")
	case modeledFailure:
		span.SetAttributes(attribute.String("hearth.outcome", "failed"), attribute.String("error.type", "tool_failed"))
	default:
		span.SetAttributes(attribute.String("hearth.outcome", "succeeded"))
	}
	span.End()
}

// startQueueSpan starts the span covering a turn's wait for its conversation,
// which another turn may hold.
//
//nolint:spancheck // The caller ends the returned span.
func startQueueSpan(ctx context.Context) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.turn.queue")
}

// startStarterQuestionsSpan starts the root span of one starter-question pass.
//
//nolint:spancheck // The caller ends the returned span.
func startStarterQuestionsSpan(ctx context.Context) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "agent.starter_questions.refresh")
}

func failSpan(span trace.Span, code string) {
	span.SetAttributes(attribute.String("error.type", code))
	span.SetStatus(codes.Error, code)
}
