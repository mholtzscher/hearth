package zigbee2mqtt //nolint:testpackage // Tests the package's span boundaries through its runtime seams.

import (
	"context"
	"encoding/json"
	"testing"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"
)

// recordingTracer installs a recording TracerProvider for one test and returns
// the provider and its recorder.
func recordingTracer(t *testing.T) (*sdktrace.TracerProvider, *tracetest.SpanRecorder) {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	provider := sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder))
	otel.SetTracerProvider(provider)
	// Restoring the original global delegate cannot detach a provider once
	// set, so install a no-op one.
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return provider, recorder
}

// endedSpan returns the single ended span with the given name.
func endedSpan(t *testing.T, recorder *tracetest.SpanRecorder, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	var found sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() != name {
			continue
		}
		if found != nil {
			t.Fatalf("multiple %q spans recorded", name)
		}
		found = span
	}
	if found == nil {
		t.Fatalf("no %q span recorded; spans = %v", name, spanNames(recorder))
	}
	return found
}

// spanNames returns every ended span name in order.
func spanNames(recorder *tracetest.SpanRecorder) []string {
	names := make([]string, 0, len(recorder.Ended()))
	for _, span := range recorder.Ended() {
		names = append(names, span.Name())
	}
	return names
}

// spanAttribute returns one span attribute value.
func spanAttribute(t *testing.T, span sdktrace.ReadOnlySpan, key string) attribute.Value {
	t.Helper()
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value
		}
	}
	t.Fatalf("span %q has no %q attribute", span.Name(), key)
	return attribute.Value{}
}

// spanAttributeOptional returns an attribute value when it is present.
func spanAttributeOptional(span sdktrace.ReadOnlySpan, key string) (attribute.Value, bool) {
	for _, attr := range span.Attributes() {
		if string(attr.Key) == key {
			return attr.Value, true
		}
	}
	return attribute.Value{}, false
}

// TestConnectionSpanRecordsGenerationAndFixedFailure protects one MQTT
// generation per connect span: the generation number and the fixed failure code
// belong on the span, never error text or broker identity.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectionSpanRecordsGenerationAndFixedFailure(t *testing.T) {
	_, recorder := recordingTracer(t)
	session := newFakeSession(&runtimeRecorder{})
	z2m := newRuntimeAdapter(t, session, &fakeDialer{})
	if _, err := z2m.runConnection(context.Background(), 4); err == nil {
		t.Fatal("runConnection without a broker succeeded")
	}

	span := endedSpan(t, recorder, "adapter.connect")
	if generation := spanAttribute(t, span, "hearth.connection.generation").AsInt64(); generation != 4 {
		t.Fatalf("generation = %d, want 4", generation)
	}
	if errorType := spanAttribute(t, span, "error.type").AsString(); errorType != "upstream_connection_failed" {
		t.Fatalf("error.type = %q, want upstream_connection_failed", errorType)
	}
	if span.Status().Code != codes.Error {
		t.Fatalf("span status = %v, want an error", span.Status())
	}
}

// TestReconcileSpanRecordsDeviceCounts protects reconciliation telemetry: one
// span covers registration and availability, carrying only integer outcomes.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestReconcileSpanRecordsDeviceCounts(t *testing.T) {
	_, recorder := recordingTracer(t)
	logRecorder := &runtimeRecorder{}
	session := newFakeSession(logRecorder)
	z2m := newRuntimeAdapter(t, session, &fakeDialer{})
	startCoordinator(t, z2m)

	unsupported := eligibleDevice()
	unsupported.IEEEAddress = "0x00124b0000000009"
	unsupported.FriendlyName = "fixture-unsupported"
	unsupported.Supported = false
	payload, err := json.Marshal([]upstreamDevice{eligibleDevice(), unsupported})
	if err != nil {
		t.Fatal(err)
	}
	inventory, err := discoverInventory(payload)
	if err != nil {
		t.Fatal(err)
	}
	state := &connectionSync{
		inventory:    &inventory,
		availability: make(map[string]availabilityEvidence),
	}
	// The run context owns shutdown; this reconciliation completes normally.
	runContext := context.Background()
	if err = z2m.reconcile(
		runContext,
		context.Background(),
		1,
		newFakeConnection(logRecorder),
		func(error) {},
		state,
	); err != nil {
		t.Fatal(err)
	}

	span := endedSpan(t, recorder, "adapter.reconcile")
	counts := map[string]int64{
		"hearth.reconcile.discovered": spanAttribute(t, span, "hearth.reconcile.discovered").AsInt64(),
		"hearth.reconcile.registered": spanAttribute(t, span, "hearth.reconcile.registered").AsInt64(),
		"hearth.reconcile.rejected":   spanAttribute(t, span, "hearth.reconcile.rejected").AsInt64(),
	}
	want := map[string]int64{
		"hearth.reconcile.discovered": 2,
		"hearth.reconcile.registered": 1,
		"hearth.reconcile.rejected":   1,
	}
	for key, value := range want {
		if counts[key] != value {
			t.Fatalf("%s = %d, want %d", key, counts[key], value)
		}
	}
	if outcome := spanAttribute(t, span, "hearth.outcome").AsString(); outcome != "succeeded" {
		t.Fatalf("outcome = %q, want succeeded", outcome)
	}
}

// TestCommandWriteSpanStaysInTheCommandTrace protects the MQTT write span: it
// is a child of the incoming Command context, records the FIFO wait, and ends
// with the fixed success outcome.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteSpanStaysInTheCommandTrace(t *testing.T) {
	provider, recorder := recordingTracer(t)
	logRecorder := &runtimeRecorder{}
	session := newFakeSession(logRecorder)
	z2m, _, _, device := commandReadyAdapter(t, logRecorder, session)

	commandContext, commandSpan := provider.Tracer("test").Start(context.Background(), "adapter.command.handle")
	responder := newFakeResponder(logRecorder, session)
	if err := z2m.HandleCommand(
		commandContext,
		testCommand(device.entities[0].entityID, `{"value":true}`),
		responder,
	); err != nil {
		t.Fatal(err)
	}
	commandSpan.End()

	span := endedSpan(t, recorder, "adapter.command.write")
	if span.Parent().SpanID() != commandSpan.SpanContext().SpanID() {
		t.Fatal("command write span is not a child of the incoming Command context")
	}
	if queued := spanAttribute(t, span, "hearth.command.queued_ms").AsInt64(); queued < 0 {
		t.Fatalf("hearth.command.queued_ms = %d, want a non-negative wait", queued)
	}
	if outcome := spanAttribute(t, span, "hearth.outcome").AsString(); outcome != "succeeded" {
		t.Fatalf("outcome = %q, want succeeded", outcome)
	}
	if _, found := spanAttributeOptional(span, "error.type"); found {
		t.Fatal("successful command write recorded error.type")
	}
}

// TestCommandWriteDeadlineIsAModeledFailure protects the expired-Command write
// span: the Command deadline is a modeled outcome with a fixed code, so the
// span records failed without an Error status.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteDeadlineIsAModeledFailure(t *testing.T) {
	_, recorder := recordingTracer(t)
	logRecorder := &runtimeRecorder{}
	session := newFakeSession(logRecorder)
	z2m, _, connection, device := commandReadyAdapter(t, logRecorder, session)
	connection.onPublish = func(context.Context, *fakeConnection, string, []byte) error {
		return context.DeadlineExceeded
	}

	responder := newFakeResponder(logRecorder, session)
	// The handler reports the deadline to its caller; the span outcome is what
	// this test protects.
	_ = z2m.HandleCommand(
		context.Background(),
		testCommand(device.entities[0].entityID, `{"value":true}`),
		responder,
	)

	span := endedSpan(t, recorder, "adapter.command.write")
	if outcome := spanAttribute(t, span, "hearth.outcome").AsString(); outcome != "failed" {
		t.Fatalf("outcome = %q, want failed", outcome)
	}
	if errorType := spanAttribute(t, span, "error.type").AsString(); errorType != commandDeadlineCode {
		t.Fatalf("error.type = %q, want %s", errorType, commandDeadlineCode)
	}
	if span.Status().Code != codes.Unset {
		t.Fatalf("span status = %v, want unset for a modeled failure", span.Status())
	}
}
