package devices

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

// startAwaitObservationSpan starts the span covering an accepted Command's
// wait for the Observation that completes it. The Observation is committed by
// a separate ingest trace; the span records its ID so that trace can be found
// by hearth.observation.id.
//
//nolint:spancheck // The caller ends the returned span.
func startAwaitObservationSpan(ctx context.Context, commandID CommandID) trace.Span {
	_, span := otel.Tracer(tracerName).Start(ctx, "devices.command.await_observation",
		trace.WithAttributes(attribute.String("hearth.command.id", string(commandID))))
	return span
}

// recordObservationArrived records the Observation that completed a Command.
func recordObservationArrived(span trace.Span, result CommandResult) {
	span.SetAttributes(attribute.String("hearth.outcome", string(result.Outcome)))
	if result.ObservationID != nil {
		span.SetAttributes(attribute.String("hearth.observation.id", string(*result.ObservationID)))
	}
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
			attribute.String("hearth.command.id", string(commandID)),
			attribute.String("hearth.entity.id", string(input.EntityID)),
			attribute.String("hearth.command.operation", string(input.OperationName)),
		)
	}
	if err == nil {
		span.SetAttributes(attribute.String("hearth.outcome", string(result.Outcome)))
		commandCounter().Add(context.Background(), 1,
			metric.WithAttributes(attribute.String("hearth.outcome", string(result.Outcome))))
		span.End()
		return
	}
	code := commandErrorCode(err)
	span.SetAttributes(attribute.String("error.type", code))
	commandCounter().Add(context.Background(), 1, metric.WithAttributes(attribute.String("error.type", code)))
	// Rejections and an early caller exit are expected outcomes; only an
	// unexpected failure is a fault for the operator.
	if code == "command_failed" {
		span.SetStatus(codes.Error, code)
	}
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

// commandCounter counts finished ExecuteCommand calls by outcome or fixed
// failure code. The instrument is built once on the global MeterProvider.
//
//nolint:gochecknoglobals // Built once on the global MeterProvider, which is itself process-wide.
var commandCounter = sync.OnceValue(func() metric.Int64Counter {
	counter, err := otel.Meter(tracerName).Int64Counter("hearth.commands",
		metric.WithDescription("Finished Command executions by outcome or error.type."),
		metric.WithUnit("{command}"))
	if err != nil {
		return noop.Int64Counter{}
	}
	return counter
})
