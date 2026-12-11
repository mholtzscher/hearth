package agent

import (
	"context"
	"errors"
	"log/slog"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
	"go.opentelemetry.io/otel/attribute"
)

// turnModel marks failures at the actual model call, not the enclosing runner.
// Turns use Generate only; nil output must be rejected here, before ADK's
// tool-call checker dereferences it. ADK supplies tools through model options.
type turnModel struct {
	model.BaseChatModel

	trace *turnTrace
}

func (boundary turnModel) Generate(
	ctx context.Context,
	messages []*schema.Message,
	options ...model.Option,
) (*schema.Message, error) {
	// A shown Question ends the turn here. Ending it in the model call rather
	// than with ReturnDirectly lets the model retry an ask_user call it got wrong.
	if boundary.trace.questionAsked() {
		return questionClosing(), nil
	}
	ctx, span := startModelSpan(ctx, boundary.trace.service.provider)
	defer span.End()
	response, err := boundary.BaseChatModel.Generate(ctx, messages, options...)
	if err != nil {
		// The turn's own cancellation or deadline is not a provider fault, so the
		// boundary span stays unset. A dependency's context error still keeps its
		// failure origin.
		if !ownerEnded(ctx, err) {
			failSpan(span, modelFailureCode(err))
		}
		return nil, modelError{err: err}
	}
	if response == nil {
		failSpan(span, modelFailureCode(errModelResponseInvalid))
		return nil, modelError{err: errModelResponseInvalid}
	}
	if meta := response.ResponseMeta; meta != nil && meta.Usage != nil {
		boundary.trace.recordUsage(meta.Usage.PromptTokens, meta.Usage.CompletionTokens)
		span.SetAttributes(
			attribute.Int("gen_ai.usage.input_tokens", meta.Usage.PromptTokens),
			attribute.Int("gen_ai.usage.cache_read.input_tokens", meta.Usage.PromptTokenDetails.CachedTokens),
			attribute.Int("gen_ai.usage.output_tokens", meta.Usage.CompletionTokens),
		)
		boundary.trace.service.logger.LogAttrs(ctx, slog.LevelDebug, "agent model usage",
			slog.String("event", "agent.model_usage"),
			slog.String("conversation_id", boundary.trace.conversationID),
			slog.String("provider", string(boundary.trace.service.provider)),
			slog.Int("input_tokens", meta.Usage.PromptTokens),
			slog.Int("cached_input_tokens", meta.Usage.PromptTokenDetails.CachedTokens),
			slog.Int("cache_write_input_tokens", meta.Usage.PromptTokenDetails.CacheWriteTokens),
			slog.Int("output_tokens", meta.Usage.CompletionTokens),
		)
	}
	// Providers validate completion syntax; the turn owns whether silence is a
	// complete answer. Only a committed presentation in this turn permits it.
	if response.Content == "" && len(response.ToolCalls) == 0 && !boundary.trace.hasArtifacts() {
		failSpan(span, modelFailureCode(errModelResponseInvalid))
		return nil, modelError{err: errModelResponseInvalid}
	}
	return response, nil
}

// ownerEnded reports whether this turn's own context ended the model call. Only
// a context error that names the turn's cancellation or deadline counts; a
// provider or dependency failure keeps its own boundary code.
func ownerEnded(ctx context.Context, err error) bool {
	if !errors.Is(err, context.Canceled) && !errors.Is(err, context.DeadlineExceeded) {
		return false
	}
	return errors.Is(ctx.Err(), context.Canceled) || errors.Is(ctx.Err(), context.DeadlineExceeded)
}
