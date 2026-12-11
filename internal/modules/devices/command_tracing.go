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

// Fixed Command failure codes that have no durable CommandFailureCode
// counterpart. Only commandFailed is a fault for the operator; the caller's
// deadline is a modeled outcome of the caller's wait.
const (
	callerDeadlineExceeded = "caller_deadline_exceeded"
	commandFailed          = "command_failed"
)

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
		recordCommandOutcome(span, string(result.Outcome), "")
		span.End()
		return
	}
	// A caller that stops waiting owns the cancellation; it is not a fault and
	// carries no failure code. The admitted worker finishes on its own.
	if errors.Is(err, context.Canceled) {
		recordCommandOutcome(span, "cancelled", "")
		span.End()
		return
	}
	code, fault := commandErrorCode(err)
	recordCommandOutcome(span, "failed", code)
	// Modeled rejections, timeouts, and the caller's own deadline are expected
	// outcomes; only an unexpected failure is a fault for the operator.
	if fault {
		span.SetStatus(codes.Error, code)
	}
	span.End()
}

// recordCommandOutcome sets the outcome attributes on the span and the
// matching counter, including the fixed failure code when there is one.
func recordCommandOutcome(span trace.Span, outcome, errorType string) {
	attributes := []attribute.KeyValue{attribute.String("hearth.outcome", outcome)}
	if errorType != "" {
		attributes = append(attributes, attribute.String("error.type", errorType))
	}
	span.SetAttributes(attributes...)
	commandCounter().Add(context.Background(), 1, metric.WithAttributes(attributes...))
}

// commandErrorCode returns the fixed code for a Command failure and whether
// that failure is a fault for the operator. The caller's cancellation is
// classified before this lookup; the caller's deadline is a modeled failure
// because ExecuteCommand's own outcome wait reports its expiry as
// ErrOutcomeTimeout.
func commandErrorCode(err error) (string, bool) {
	switch {
	case errors.Is(err, context.DeadlineExceeded):
		return callerDeadlineExceeded, false
	case errors.Is(err, ErrCommandUnavailable):
		return "command_unavailable", false
	case errors.Is(err, ErrInvalidCommand):
		return "invalid_command", false
	case errors.Is(err, ErrEntityDisabled):
		return string(CommandFailureEntityDisabled), false
	case errors.Is(err, ErrEntityUnavailable):
		return string(CommandFailureEntityUnavailable), false
	case errors.Is(err, ErrUpstreamRejected):
		return string(CommandFailureUpstreamRejected), false
	case errors.Is(err, ErrOutcomeTimeout):
		return string(CommandFailureOutcomeTimeout), false
	case errors.Is(err, adapters.ErrAdapterUnhealthy):
		return string(CommandFailureAdapterUnhealthy), false
	default:
		return commandFailed, true
	}
}

// commandCounter counts finished ExecuteCommand calls by outcome or fixed
// failure code. The instrument is built once on the global MeterProvider.
//
//nolint:gochecknoglobals // Built once on the global MeterProvider, which is itself process-wide.
var commandCounter = sync.OnceValue(newCommandCounter)

func newCommandCounter() metric.Int64Counter {
	counter, err := otel.Meter(tracerName).Int64Counter("hearth.commands",
		metric.WithDescription("Finished Command executions by outcome or error.type."),
		metric.WithUnit("{command}"))
	if err != nil {
		return noop.Int64Counter{}
	}
	return counter
}
