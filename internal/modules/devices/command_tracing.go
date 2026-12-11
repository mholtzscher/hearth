package devices

import (
	"context"
	"errors"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/trace"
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
	if result.ObservationID != nil {
		span.SetAttributes(attribute.String("hearth.observation.id", string(*result.ObservationID)))
	}
}

// endCommandSpan records the Command, Entity, and Operation identity and ends
// the span. The Entity ID and Operation name are recorded only once a Command
// record exists, because until validation they are raw request input. Outcomes
// belong to command.completed; the span carries no status or code.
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
	span.End()
}
