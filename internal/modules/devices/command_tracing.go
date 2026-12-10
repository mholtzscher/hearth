package devices

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	"go.opentelemetry.io/otel/trace"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

// tracerName is the instrumentation scope for Devices spans.
const tracerName = "github.com/mholtzscher/hearth/internal/modules/devices"

// startCommandSpan starts the span that covers one ExecuteCommand call, from
// validation through the caller's wait. The admitted worker's dispatch spans
// are its children and may outlive it when the caller leaves early.
//
//nolint:spancheck // The caller ends the returned span.
func startCommandSpan(ctx context.Context) (context.Context, trace.Span) {
	return otel.Tracer(tracerName).Start(ctx, "devices.execute_command")
}

// endCommandSpan records the Command ID, the outcome, or a fixed failure code,
// and ends the span. The Entity ID and Operation name are recorded only once a
// Command record exists, because until validation they are raw request input.
// Error text is never recorded.
func endCommandSpan(span trace.Span, input CommandInput, result CommandResult, err error) {
	commandID := result.CommandID
	if executionErr, ok := errors.AsType[*CommandExecutionError](err); ok {
		commandID = executionErr.CommandID
	}
	if commandID != "" {
		span.SetAttributes(
			attribute.String("command_id", string(commandID)),
			attribute.String("entity_id", string(input.EntityID)),
			attribute.String("operation", string(input.OperationName)),
		)
	}
	if err == nil {
		span.SetAttributes(attribute.String("outcome", string(result.Outcome)))
		span.End()
		return
	}
	code := commandErrorCode(err)
	span.SetAttributes(attribute.String("error_code", code))
	if code == "caller_cancelled" {
		span.End()
		return
	}
	span.SetStatus(codes.Error, code)
	span.End()
}

func commandErrorCode(err error) string {
	switch {
	case errors.Is(err, context.Canceled), errors.Is(err, context.DeadlineExceeded):
		return "caller_cancelled"
	case errors.Is(err, ErrCommandUnavailable):
		return "command_unavailable"
	case errors.Is(err, ErrInvalidCommand):
		return "invalid_command"
	case errors.Is(err, ErrEntityDisabled):
		return "entity_disabled"
	case errors.Is(err, adapters.ErrAdapterUnhealthy):
		return "adapter_unhealthy"
	default:
		return "command_failed"
	}
}
