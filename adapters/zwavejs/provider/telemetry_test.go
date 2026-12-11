package zwavejs //nolint:testpackage // Telemetry tests exercise the private span boundaries.

import (
	"context"
	"encoding/json"
	"errors"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

// recordSpans replaces the process-wide TracerProvider and records every ended span.
func recordSpans(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

// endedSpan finds one ended span by its fixed name.
func endedSpan(t *testing.T, spans []sdktrace.ReadOnlySpan, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	for _, span := range spans {
		if span.Name() == name {
			return span
		}
	}
	t.Fatalf("missing %s span", name)
	return nil
}

// spanAttribute returns one span attribute value.
func spanAttribute(t *testing.T, span sdktrace.ReadOnlySpan, key string) attribute.Value {
	t.Helper()
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value
		}
	}
	t.Fatalf("span %s is missing attribute %s", span.Name(), key)
	return attribute.Value{}
}

// This test protects the connection generation and reconcile spans: both carry fixed safe attributes, the reconcile
// span nests under its generation, and graceful shutdown is not a failed generation.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectionGenerationSpans(t *testing.T) {
	recorder := recordSpans(t)
	events := &runtimeRecorder{}
	session := newRuntimeSession(events)
	connection := newFakeConnection(
		events,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeFixture(testNodeID, "Hallway Dimmer")),
	)
	dialer := &fakeDialer{connections: []*fakeConnection{connection}}
	zwave := newRuntimeAdapter(t, session, dialer)

	ctx, cancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() { done <- zwave.Run(ctx) }()
	waitForRoutesActivated(t, session)
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("Adapter.Run returned %v", err)
		}
	case <-time.After(harnessTimeout):
		t.Fatal("Adapter.Run did not stop")
	}

	spans := recorder.Ended()
	connect := endedSpan(t, spans, "adapter.connect")
	reconcile := endedSpan(t, spans, "adapter.reconcile")
	if got := spanAttribute(t, connect, "hearth.connection.generation").AsInt64(); got != 1 {
		t.Fatalf("connection generation = %d, want 1", got)
	}
	if got := spanAttribute(t, reconcile, "hearth.reconcile.discovered").AsInt64(); got != 1 {
		t.Fatalf("discovered = %d, want 1", got)
	}
	if got := spanAttribute(t, reconcile, "hearth.reconcile.registered").AsInt64(); got != 1 {
		t.Fatalf("registered = %d, want 1", got)
	}
	if got := spanAttribute(t, reconcile, "hearth.reconcile.isolated").AsInt64(); got != 0 {
		t.Fatalf("isolated = %d, want 0", got)
	}
	if reconcile.Parent().SpanID() != connect.SpanContext().SpanID() {
		t.Fatalf("reconcile parent = %s, want connect span %s",
			reconcile.Parent().SpanID(), connect.SpanContext().SpanID())
	}
	for _, span := range []sdktrace.ReadOnlySpan{connect, reconcile} {
		if span.Status().Code != codes.Unset {
			t.Fatalf("%s status = %v, want unset", span.Name(), span.Status())
		}
		if got := spanAttribute(t, span, "hearth.outcome").AsString(); got != "succeeded" {
			t.Fatalf("%s outcome = %s, want succeeded", span.Name(), got)
		}
	}
}

// This test protects the Command write span: it is a child of the Command handler's context and records only the
// canonical Command ID and the measured queue time.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteSpanJoinsHandlerTrace(t *testing.T) {
	recorder := recordSpans(t)
	events := &runtimeRecorder{}
	session := newRuntimeSession(events)
	connection := newFakeConnection(
		events,
		versionFixture(),
		snapshotFixture(testHomeID, switchNodeFixture(testNodeID, "Kitchen Switch")),
	)
	connection.pollValueHook = func(context.Context, int, valueID) (json.RawMessage, time.Time, error) {
		return json.RawMessage("true"), time.Now().UTC(), nil
	}
	dialer := &fakeDialer{connections: []*fakeConnection{connection}}
	zwave := newRuntimeAdapter(t, session, dialer)
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	handlerContext, handlerSpan := otel.Tracer("test").Start(context.Background(), "test.command.handle")
	responder := newFakeResponder(events, session)
	command := commandFixture(routeEntityID(testNodeID, "power"), `{"value":true}`, time.Now().Add(time.Minute))
	result := make(chan error, 1)
	go func() { result <- zwave.HandleCommand(handlerContext, command, responder) }()
	select {
	case err := <-result:
		if err != nil {
			t.Fatalf("Command error: %v", err)
		}
	case <-time.After(harnessTimeout):
		t.Fatal("Command did not respond")
	}
	handlerSpan.End()

	span := endedSpan(t, recorder.Ended(), "adapter.command.write")
	if span.Parent().SpanID() != handlerSpan.SpanContext().SpanID() {
		t.Fatalf("write parent = %s, want handler span %s",
			span.Parent().SpanID(), handlerSpan.SpanContext().SpanID())
	}
	if got := spanAttribute(t, span, "hearth.command.id").AsString(); got != "cmd-test" {
		t.Fatalf("Command ID = %s, want cmd-test", got)
	}
	queued := spanAttribute(t, span, "hearth.command.queued_ms")
	if queued.Type() != attribute.INT64 || queued.AsInt64() < 0 {
		t.Fatalf("queued_ms = %v, want a non-negative integer", queued)
	}
	if span.Status().Code != codes.Unset {
		t.Fatalf("write status = %v, want unset", span.Status())
	}
}

// TestCommandWriteSpanOutcomes protects node.set_value span classification: refused and rejected writes are modeled
// failures with their own codes, an expired Command is a modeled ambiguous write, shutdown cancellation is not a
// failure, and a transport fault keeps Error status.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteSpanOutcomes(t *testing.T) {
	recorder := recordSpans(t)
	shutdown, cancel := context.WithCancel(context.Background())
	cancel()
	for _, test := range []struct {
		name      string
		shutdown  context.Context
		err       error
		outcome   string
		errorType string
		status    codes.Code
	}{
		{name: "success", shutdown: context.Background(), outcome: "succeeded", status: codes.Unset},
		{name: "refused", shutdown: context.Background(), err: &setValueRefusedError{Status: setValueStatusNoDeviceSupport},
			outcome: "failed", errorType: codeSetValueRefused, status: codes.Unset},
		{name: "rejected", shutdown: context.Background(), err: &upstreamRejectionError{ErrorCode: "zwave_error"},
			outcome: "failed", errorType: codeUpstreamRejected, status: codes.Unset},
		{name: "deadline", shutdown: context.Background(), err: context.DeadlineExceeded,
			outcome: "failed", errorType: codeAmbiguousSetValue, status: codes.Unset},
		{name: "shutdown cancellation", shutdown: shutdown, err: context.Canceled,
			outcome: "cancelled", status: codes.Unset},
		{name: "transport fault", shutdown: context.Background(), err: errors.New("synthetic transport failure"),
			outcome: "failed", errorType: codeUpstreamConnectionFailed, status: codes.Error},
	} {
		t.Run(test.name, func(t *testing.T) {
			_, span := adapter.StartCycle(context.Background(), "adapter.command.write")
			finishCommandWrite(test.shutdown, span, test.err)

			spans := recorder.Ended()
			ended := spans[len(spans)-1]
			attributes := make(map[string]string, len(ended.Attributes()))
			for _, attr := range ended.Attributes() {
				attributes[string(attr.Key)] = attr.Value.AsString()
			}
			if attributes["hearth.outcome"] != test.outcome || attributes["error.type"] != test.errorType ||
				ended.Status().Code != test.status {
				t.Fatalf("span = %v, attributes = %v", ended.Status(), attributes)
			}
		})
	}
}
