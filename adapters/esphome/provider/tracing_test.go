package esphome //nolint:testpackage // Tests the unexported connection and Command-write cycles.

import (
	"context"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/attribute"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace"
	"go.opentelemetry.io/otel/trace/noop"

	"github.com/mholtzscher/hearth/adapters/esphome/provider/nativeapi"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

// registerContextSession records the context Register runs under.
type registerContextSession struct {
	*fakeSession

	registerContext context.Context
}

func (session *registerContextSession) Register(
	ctx context.Context,
	registration adapter.Registration,
) (adapter.Binding, error) {
	session.registerContext = ctx
	return session.fakeSession.Register(ctx, registration)
}

// writeConn records one native-API Command write and its configured failure.
type writeConn struct {
	nativeapi.Conn

	err error
}

func (connection *writeConn) Send(context.Context, nativeapi.Command) error { return connection.err }

func spanAttributes(span sdktrace.ReadOnlySpan) map[attribute.Key]attribute.Value {
	attrs := make(map[attribute.Key]attribute.Value, len(span.Attributes()))
	for _, attr := range span.Attributes() {
		attrs[attr.Key] = attr.Value
	}
	return attrs
}

// This test protects the connect cycle: one successful attempt is one span with
// a canonical Device ID, and registration joins its trace.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectCycleTracesConnectionAndJoinsRegistration(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	device := harnessDevice(t, "02:00:00:00:00:01", "one")
	session := &registerContextSession{fakeSession: &fakeSession{}}
	dialer := newPipeDialer()
	dialer.devices["one"] = testDevice("02:00:00:00:00:01")
	instance, err := newAdapter(
		session,
		Config{Static: []Device{device}},
		slog.New(slog.DiscardHandler),
		dialer,
		harnessTiming(),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	result := newWorker(instance, 0, device, nil).attempt(context.Background())
	if result.err != nil {
		t.Fatalf("connect: %v", result.err)
	}
	t.Cleanup(func() { _ = result.conn.Close() })

	spans := recorder.Ended()
	if len(spans) != 1 || spans[0].Name() != "adapter.connect" {
		t.Fatalf("spans = %v, want one adapter.connect", spans)
	}
	span := spans[0]
	attrs := spanAttributes(span)
	if span.Status().Code != codes.Unset || attrs["hearth.outcome"].AsString() != "succeeded" {
		t.Fatalf("status = %v outcome = %q", span.Status(), attrs["hearth.outcome"].AsString())
	}
	if deviceID := attrs["hearth.device.id"].AsString(); !strings.HasPrefix(deviceID, "dev_") {
		t.Fatalf("device ID = %q, want a canonical Device ID", deviceID)
	}
	if len(attrs) != 2 {
		t.Fatalf("attributes = %v, want only the Device ID and outcome", attrs)
	}
	if trace.SpanContextFromContext(session.registerContext).TraceID() != span.SpanContext().TraceID() {
		t.Fatal("registration did not join the connect trace")
	}
}

// This test protects connect failure classification: a transport failure records
// the existing fixed reason code and fails the span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestConnectCycleRecordsFixedReasonCode(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	device := harnessDevice(t, "02:00:00:00:00:01", "one")
	dialer := newPipeDialer()
	dialer.setFailure("one", errors.New("connection refused"))
	instance, err := newAdapter(
		&fakeSession{},
		Config{Static: []Device{device}},
		slog.New(slog.DiscardHandler),
		dialer,
		harnessTiming(),
		nil,
	)
	if err != nil {
		t.Fatal(err)
	}
	result := newWorker(instance, 0, device, nil).attempt(context.Background())
	if result.err == nil {
		t.Fatal("failed connection accepted")
	}

	spans := recorder.Ended()
	if len(spans) != 1 {
		t.Fatalf("spans = %v, want one adapter.connect", spans)
	}
	span := spans[0]
	attrs := spanAttributes(span)
	if span.Status().Code != codes.Error || span.Status().Description != reasonDeviceUnreachable ||
		attrs["error.type"].AsString() != reasonDeviceUnreachable ||
		attrs["hearth.outcome"].AsString() != "failed" {
		t.Fatalf("status = %v attributes = %v", span.Status(), attrs)
	}
}

// This test protects the Command-write cycle: the write carries the Entity and
// its queue delay, and a failed write records only a fixed code.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteCycleRecordsQueuedTime(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	handlerContext, handlerSpan := otel.Tracer("test").Start(context.Background(), "adapter.command.handle")
	queued := func() *commandAttempt {
		return &commandAttempt{
			request: &commandRequest{
				deadline:       time.Now().Add(time.Second),
				queuedAt:       time.Now().Add(-20 * time.Millisecond),
				handlerContext: handlerContext,
				responder:      &fakeResponder{},
				result:         make(chan error, 1),
			},
			route:  boundRoute{entityRoute: entityRoute{Kind: routeSwitchPower}, EntityID: "ent_light"},
			native: nativeapi.SwitchCommand{Key: 1, On: true},
		}
	}
	okAttempt := queued()
	if err := writeCommand(context.Background(), &generation{conn: &writeConn{}}, okAttempt); err != nil {
		t.Fatalf("write: %v", err)
	}
	failing := queued()
	failing.request.queuedAt = time.Time{}
	failure := errors.New("write interrupted")
	if err := writeCommand(
		context.Background(),
		&generation{conn: &writeConn{err: failure}},
		failing,
	); !errors.Is(err, failure) {
		t.Fatalf("write failure = %v", err)
	}
	handlerSpan.End()

	spans := recorder.Ended()
	if len(spans) != 3 || spans[0].Name() != "adapter.command.write" ||
		spans[1].Name() != "adapter.command.write" {
		t.Fatalf("spans = %v, want two adapter.command.write", spans)
	}
	for _, writeSpan := range spans[:2] {
		if writeSpan.Parent().SpanID() != handlerSpan.SpanContext().SpanID() {
			t.Fatal("Command write did not join the Command handler trace")
		}
	}
	attrs := spanAttributes(spans[0])
	if attrs["hearth.entity.id"].AsString() != "ent_light" ||
		attrs["hearth.command.queued_ms"].AsInt64() < 20 ||
		attrs["hearth.outcome"].AsString() != "succeeded" {
		t.Fatalf("attributes = %v", attrs)
	}
	failedAttrs := spanAttributes(spans[1])
	if spans[1].Status().Code != codes.Error || failedAttrs["error.type"].AsString() != "command_write_failed" {
		t.Fatalf("failed write status = %v attributes = %v", spans[1].Status(), failedAttrs)
	}
	if _, measured := failedAttrs["hearth.command.queued_ms"]; measured {
		t.Fatal("unmeasurable queue delay was recorded")
	}
}

// TestCommandWriteDeadlineIsModeled protects the Command-deadline write: a
// write ended by the Command's own deadline is a modeled failure, while the
// shorter frame-write timeout stays a fault.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandWriteDeadlineIsModeled(t *testing.T) {
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })

	attempt := func(deadline time.Time) *commandAttempt {
		return &commandAttempt{
			request: &commandRequest{
				deadline:  deadline,
				queuedAt:  time.Now().Add(-time.Millisecond),
				responder: &fakeResponder{},
				result:    make(chan error, 1),
			},
			route:  boundRoute{entityRoute: entityRoute{Kind: routeSwitchPower}, EntityID: "ent_light"},
			native: nativeapi.SwitchCommand{Key: 1, On: true},
		}
	}
	expired := &writeConn{err: context.DeadlineExceeded}
	// The Command deadline is earlier than the frame-write timeout.
	if err := writeCommand(
		context.Background(),
		&generation{conn: expired},
		attempt(time.Now().Add(time.Second)),
	); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("Command-deadline write = %v", err)
	}
	// The frame-write timeout is earlier than the Command deadline.
	if err := writeCommand(
		context.Background(),
		&generation{conn: expired},
		attempt(time.Now().Add(time.Hour)),
	); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("write-timeout write = %v", err)
	}

	spans := recorder.Ended()
	if len(spans) != 2 {
		t.Fatalf("ended spans = %d, want 2", len(spans))
	}
	commandDeadline := spanAttributes(spans[0])
	if commandDeadline["hearth.outcome"].AsString() != "failed" ||
		commandDeadline["error.type"].AsString() != commandDeadlineCode || spans[0].Status().Code != codes.Unset {
		t.Fatalf("Command-deadline span = %v, attributes = %v", spans[0].Status(), commandDeadline)
	}
	writeTimeout := spanAttributes(spans[1])
	if writeTimeout["hearth.outcome"].AsString() != "failed" ||
		writeTimeout["error.type"].AsString() != "command_write_failed" || spans[1].Status().Code != codes.Error {
		t.Fatalf("write-timeout span = %v, attributes = %v", spans[1].Status(), writeTimeout)
	}
}
