package agent //nolint:testpackage // Exercises the package-private span-ending classification.

import (
	"context"
	"errors"
	"fmt"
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
)

// installTurnTelemetry replaces the process-wide providers with recorders and
// rebuilds the lazily built Agent instruments against them, so each test
// observes exactly its own span and metric points. Cleanup installs noop
// providers instead of restoring the previous ones, because the global delegate
// stays bound to the last provider set.
func installTurnTelemetry(t *testing.T) (*tracetest.SpanRecorder, *sdkmetric.ManualReader) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	reader := sdkmetric.NewManualReader()
	otel.SetMeterProvider(sdkmetric.NewMeterProvider(sdkmetric.WithReader(reader)))
	resetAgentMetrics()
	t.Cleanup(func() {
		otel.SetTracerProvider(nooptrace.NewTracerProvider())
		otel.SetMeterProvider(noopmetric.NewMeterProvider())
		resetAgentMetrics()
	})
	return recorder, reader
}

// resetAgentMetrics rebuilds the instruments so the next increment binds the
// current global MeterProvider.
func resetAgentMetrics() { agentMetrics = sync.OnceValue(newAgentMetrics) }

// This test protects Agent turn outcome classification on the trace and the
// counter: success records completed, a turn deadline and an unexpected failure
// record hearth.outcome failed with their fixed code and Error status, and only
// a cancellation the service attributed to its own owner records cancelled with
// no code. A provider error that merely wraps [context.Canceled] stays a failure.
//
//nolint:paralleltest // Replaces process-wide providers and the Agent instruments.
func TestEndTurnSpanClassifiesOutcome(t *testing.T) {
	tests := []struct {
		name          string
		err           error
		wantOutcome   string
		wantErrorType string
		wantStatus    codes.Code
	}{
		{
			name:        "completed turn",
			wantOutcome: "completed",
			wantStatus:  codes.Unset,
		},
		{
			name:          "turn deadline",
			err:           turnDeadlineError{err: context.DeadlineExceeded},
			wantOutcome:   "failed",
			wantErrorType: "turn_deadline_exceeded",
			wantStatus:    codes.Error,
		},
		{
			name:        "owner cancellation",
			err:         turnCancellationError{err: context.Canceled},
			wantOutcome: "cancelled",
			wantStatus:  codes.Unset,
		},
		{
			name:          "provider cancellation is a failure",
			err:           fmt.Errorf("model call: %w", context.Canceled),
			wantOutcome:   "failed",
			wantErrorType: "turn_failed",
			wantStatus:    codes.Error,
		},
		{
			name:          "unexpected failure",
			err:           errors.New("provider call failed"),
			wantOutcome:   "failed",
			wantErrorType: "turn_failed",
			wantStatus:    codes.Error,
		},
	}

	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			recorder, reader := installTurnTelemetry(t)
			_, span := otel.Tracer(tracerName).Start(t.Context(), "agent.turn")

			endTurnSpan(span, test.err)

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
			assertTurnCounter(t, reader, test.wantOutcome, test.wantErrorType)
		})
	}
}

// assertTurnCounter checks the single hearth.agent.turns point this test recorded
// carries the outcome and, only on failure, the fixed code.
func assertTurnCounter(t *testing.T, reader *sdkmetric.ManualReader, wantOutcome, wantErrorType string) {
	t.Helper()
	var data metricdata.ResourceMetrics
	if err := reader.Collect(context.Background(), &data); err != nil {
		t.Fatal(err)
	}
	var points []metricdata.DataPoint[int64]
	for _, scope := range data.ScopeMetrics {
		for _, instrument := range scope.Metrics {
			if instrument.Name != "hearth.agent.turns" {
				continue
			}
			sum, ok := instrument.Data.(metricdata.Sum[int64])
			if !ok {
				t.Fatalf("hearth.agent.turns data = %T, want Sum[int64]", instrument.Data)
			}
			points = append(points, sum.DataPoints...)
		}
	}
	if len(points) != 1 {
		t.Fatalf("hearth.agent.turns points = %d, want 1", len(points))
	}
	outcome, found := points[0].Attributes.Value(attribute.Key("hearth.outcome"))
	if !found || outcome.AsString() != wantOutcome {
		t.Errorf("hearth.agent.turns hearth.outcome = %q (found %t), want %q", outcome.AsString(), found, wantOutcome)
	}
	errorType, found := points[0].Attributes.Value(attribute.Key("error.type"))
	if wantErrorType == "" {
		if found {
			t.Errorf("hearth.agent.turns error.type = %q, want no error.type", errorType.AsString())
		}
		return
	}
	if !found || errorType.AsString() != wantErrorType {
		t.Errorf("hearth.agent.turns error.type = %q (found %t), want %q", errorType.AsString(), found, wantErrorType)
	}
}
