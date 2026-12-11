package devices //nolint:testpackage // Exercises the package-private span-ending classification.

import (
	"context"
	"errors"
	"sync"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	noopmetric "go.opentelemetry.io/otel/metric/noop"
	sdkmetric "go.opentelemetry.io/otel/sdk/metric"
	"go.opentelemetry.io/otel/sdk/metric/metricdata"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	nooptrace "go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

// installCommandTelemetry replaces the process-wide providers with recorders and
// rebuilds the lazily built Command counter against them, so each test observes
// exactly its own span and metric points. Cleanup installs noop providers
// instead of restoring the previous ones, because the global delegate stays
// bound to the last provider set.
func installCommandTelemetry(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	resetCommandCounter()
	t.Cleanup(func() {
		otel.SetTracerProvider(nooptrace.NewTracerProvider())
		otel.SetMeterProvider(noopmetric.NewMeterProvider())
		resetCommandCounter()
	})
	return recorder, reader
}

// resetCommandCounter rebuilds the counter so the next increment binds the
// current global MeterProvider.
func resetCommandCounter() { commandCounter = sync.OnceValue(newCommandCounter) }

// This test protects Command outcome classification on the trace and the
// counter: success keeps its outcome, modeled failures carry
// hearth.outcome=failed plus a fixed code without failing the span, a caller
// cancellation carries no code, and only an unexpected failure sets Error
// status. The span and the counter carry the same attributes.
//
//nolint:paralleltest // Replaces process-wide providers and the Command counter.
func TestEndCommandSpanClassifiesOutcome(t *testing.T) {
	const commandID = CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	executionError := func(err error) error {
		return &CommandExecutionError{CommandID: commandID, Err: err}
	}

	tests := []struct {
		name          string
		result        CommandResult
		err           error
		wantOutcome   string
		wantErrorType string
		wantStatus    codes.Code
	}{
		{
			name:        "dispatched command",
			result:      CommandResult{CommandID: commandID, Outcome: OutcomeDispatched},
			wantOutcome: string(OutcomeDispatched),
			wantStatus:  codes.Unset,
		},
		{
			name:          "upstream rejected",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(ErrUpstreamRejected),
			wantOutcome:   "failed",
			wantErrorType: string(CommandFailureUpstreamRejected),
			wantStatus:    codes.Unset,
		},
		{
			name:          "outcome timeout",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(ErrOutcomeTimeout),
			wantOutcome:   "failed",
			wantErrorType: string(CommandFailureOutcomeTimeout),
			wantStatus:    codes.Unset,
		},
		{
			name:          "entity unavailable",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(ErrEntityUnavailable),
			wantOutcome:   "failed",
			wantErrorType: string(CommandFailureEntityUnavailable),
			wantStatus:    codes.Unset,
		},
		{
			name:          "adapter unhealthy",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(adapters.ErrAdapterUnhealthy),
			wantOutcome:   "failed",
			wantErrorType: string(CommandFailureAdapterUnhealthy),
			wantStatus:    codes.Unset,
		},
		{
			name:          "entity disabled",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(ErrEntityDisabled),
			wantOutcome:   "failed",
			wantErrorType: string(CommandFailureEntityDisabled),
			wantStatus:    codes.Unset,
		},
		{
			name:          "command unavailable",
			result:        CommandResult{},
			err:           ErrCommandUnavailable,
			wantOutcome:   "failed",
			wantErrorType: "command_unavailable",
			wantStatus:    codes.Unset,
		},
		{
			name:          "invalid command",
			result:        CommandResult{},
			err:           ErrInvalidCommand,
			wantOutcome:   "failed",
			wantErrorType: "invalid_command",
			wantStatus:    codes.Unset,
		},
		{
			name:          "caller deadline",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(context.DeadlineExceeded),
			wantOutcome:   "failed",
			wantErrorType: callerDeadlineExceeded,
			wantStatus:    codes.Unset,
		},
		{
			name:        "caller cancellation",
			result:      CommandResult{CommandID: commandID},
			err:         executionError(context.Canceled),
			wantOutcome: "cancelled",
			wantStatus:  codes.Unset,
		},
		{
			name:          "unexpected failure",
			result:        CommandResult{CommandID: commandID},
			err:           executionError(errors.New("SQLite unavailable")),
			wantOutcome:   "failed",
			wantErrorType: commandFailed,
			wantStatus:    codes.Error,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder, reader := installCommandTelemetry(t)
			_, span := otel.Tracer(tracerName).Start(t.Context(), "devices.execute_command")

			endCommandSpan(span, CommandInput{}, test.result, test.err)

			ended := recorder.Ended()
			if len(ended) != 1 {
				t.Fatalf("ended %d spans, want 1", len(ended))
			}
			recorded := ended[0]
			attributes := map[string]string{}
			for _, attr := range recorded.Attributes() {
				attributes[string(attr.Key)] = attr.Value.String()
			}
			if got := attributes["hearth.outcome"]; got != test.wantOutcome {
				t.Errorf("hearth.outcome = %q, want %q", got, test.wantOutcome)
			}
			if got := attributes["error.type"]; got != test.wantErrorType {
				t.Errorf("error.type = %q, want %q", got, test.wantErrorType)
			}
			if got := recorded.Status().Code; got != test.wantStatus {
				t.Errorf("status = %v, want %v", got, test.wantStatus)
			}
			if test.result.CommandID != "" && attributes["hearth.command.id"] != string(test.result.CommandID) {
				t.Errorf("hearth.command.id = %q, want %q", attributes["hearth.command.id"], test.result.CommandID)
			}
			assertCommandCounter(t, reader, test.wantOutcome, test.wantErrorType)
		})
	}
}

// assertCommandCounter checks the single hearth.commands point this test recorded
// carries the outcome and, only on failure, the fixed code.
func assertCommandCounter(t *testing.T, reader *sdkmetric.ManualReader, wantOutcome, wantErrorType string) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	var points []metricdata.DataPoint[int64]
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != "hearth.commands" {
				continue
			}
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("hearth.commands data = %T, want Sum[int64]", instrument.Data)
			}
			points = append(points, sum.DataPoints...)
		}
	}
	if len(points) != 1 {
		t.Fatalf("hearth.commands points = %d, want 1", len(points))
	}
	outcome, found := points[0].Attributes.Value(attribute.Key("hearth.outcome"))
	if !found || outcome.AsString() != wantOutcome {
		t.Errorf("hearth.commands hearth.outcome = %q (found %t), want %q", outcome.AsString(), found, wantOutcome)
	}
	errorType, found := points[0].Attributes.Value(attribute.Key("error.type"))
	if wantErrorType == "" {
		if found {
			t.Errorf("hearth.commands error.type = %q, want no error.type", errorType.AsString())
		}
		return
	}
	if !found || errorType.AsString() != wantErrorType {
		t.Errorf("hearth.commands error.type = %q (found %t), want %q", errorType.AsString(), found, wantErrorType)
	}
}
