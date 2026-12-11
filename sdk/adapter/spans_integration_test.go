//go:build integration

package adapter //nolint:testpackage // Asserts the SDK's NATS boundary spans and trace headers.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"go.opentelemetry.io/otel"
	"go.opentelemetry.io/otel/codes"
	sdktrace "go.opentelemetry.io/otel/sdk/trace"
	"go.opentelemetry.io/otel/sdk/trace/tracetest"
	"go.opentelemetry.io/otel/trace/noop"

	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// installSpanRecorder makes a recording provider global for one test. The
// natswire helpers read the global provider, so these tests do not run in
// parallel. Restoring a previous provider cannot detach the bound delegate, so
// cleanup installs a no-op one instead.
func installSpanRecorder(t *testing.T) *tracetest.SpanRecorder {
	t.Helper()
	recorder := tracetest.NewSpanRecorder()
	otel.SetTracerProvider(sdktrace.NewTracerProvider(sdktrace.WithSpanProcessor(recorder)))
	t.Cleanup(func() { otel.SetTracerProvider(noop.NewTracerProvider()) })
	return recorder
}

func endedSpanNamed(t *testing.T, recorder *tracetest.SpanRecorder, name string) sdktrace.ReadOnlySpan {
	t.Helper()
	var found sdktrace.ReadOnlySpan
	for _, span := range recorder.Ended() {
		if span.Name() == name {
			found = span
		}
	}
	if found == nil {
		t.Fatalf("no ended span named %q", name)
	}
	return found
}

func spanAttributes(span sdktrace.ReadOnlySpan) map[string]string {
	attributes := make(map[string]string, len(span.Attributes()))
	for _, attr := range span.Attributes() {
		attributes[string(attr.Key)] = attr.Value.String()
	}
	return attributes
}

// This test protects the fixed lifecycle span names and the heartbeat rule: a
// heartbeat sends no trace headers and starts no span, while every other
// lifecycle request names its client span from a natswire constant.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestLifecycleRequestsUseFixedSpanNamesAndHeartbeatsStayUntraced(t *testing.T) {
	recorder := installSpanRecorder(t)
	server := startServer(t, -1, t.TempDir())
	core := connectNATS(t, server.ClientURL())
	validator := compileValidator(t)
	heartbeats := make(chan string, 4)
	startSpanLifecycleResponders(t, core, validator, heartbeats)
	session, err := Connect(testContext(t), testConfig(server.ClientURL()))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	ctx := testContext(t)

	if _, err = session.Register(ctx, validRegistration("office-light")); err != nil {
		t.Fatal(err)
	}
	if _, err = session.ListOwnedMappings(ctx, OwnedMappingPageRequest{Limit: 10}); err != nil {
		t.Fatal(err)
	}
	if err = session.ReportEntityAvailability(ctx, []EntityAvailabilityReport{{
		EntityID: testEntityID, Status: AvailabilityAvailable, SourceObservedAt: time.Now().UTC(),
	}}); err != nil {
		t.Fatal(err)
	}
	if _, err = session.SetEntityEnabled(ctx, testEntityID, true); err != nil {
		t.Fatal(err)
	}
	if _, err = session.StartNotificationServer(ctx,
		func(context.Context, NotificationRequest) NotificationOutcome {
			return NotificationOutcome{Outcome: "accepted"}
		}); err != nil {
		t.Fatal(err)
	}
	if _, err = session.RegisterNotificationDestination(ctx, "home", "Home"); err != nil {
		t.Fatal(err)
	}
	if _, err = session.StartFunctionServer(ctx, []Function{functionForTest(successfulFunction)}); err != nil {
		t.Fatal(err)
	}
	if err = session.SetHealth(ctx, HealthReport{
		Status: HealthHealthy, SourceObservedAt: time.Now().UTC(),
	}); err != nil {
		t.Fatal(err)
	}
	select {
	case traceparent := <-heartbeats:
		if traceparent != "" {
			t.Fatalf("heartbeat carried traceparent %q, want none", traceparent)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("heartbeat was not sent")
	}
	if err = session.Close(); err != nil {
		t.Fatal(err)
	}

	want := []natswire.SpanName{
		natswire.AdapterClaimRequestSpan,
		natswire.AdapterRegistrationRequestSpan,
		natswire.AdapterOwnedMappingsRequestSpan,
		natswire.AdapterEntityAvailabilityRequestSpan,
		natswire.AdapterEntityEnablementRequestSpan,
		natswire.AdapterNotificationRegistrationRequestSpan,
		natswire.AdapterFunctionRegistrationRequestSpan,
		natswire.AdapterReleaseRequestSpan,
	}
	names := make(map[string]bool)
	for _, span := range recorder.Ended() {
		names[span.Name()] = true
	}
	for _, name := range want {
		if !names[string(name)] {
			t.Errorf("no span named %q", name)
		}
	}
	if names[string(natswire.AdapterHeartbeatRequestSpan)] {
		t.Fatalf("heartbeat started %q", natswire.AdapterHeartbeatRequestSpan)
	}
}

func startSpanLifecycleResponders(
	t *testing.T,
	core *natsgo.Conn,
	validator *contractsv1.Validator,
	heartbeats chan<- string,
) {
	t.Helper()
	startClaimAndReleaseResponders(t, core, validator)
	subscribe := func(wildcard string, handler func(*natsgo.Msg)) {
		if _, err := core.Subscribe(wildcard, handler); err != nil {
			t.Fatal(err)
		}
	}
	subscribe(natswire.AdapterHeartbeatWildcard(), func(message *natsgo.Msg) {
		heartbeats <- message.Header.Get("traceparent")
		request, err := natswire.Decode[adapterHeartbeatRequest](
			validator, contractsv1.AdapterHeartbeatRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode heartbeat: %v", err)
			return
		}
		respondAcceptedHeartbeat(t, validator, message, request)
	})
	subscribe(natswire.RegistrationWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[Registration](
			validator, contractsv1.RegistrationRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode registration: %v", err)
			return
		}
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.RegistrationResponseSchemaID, RegistrationResponse{
				Status: statusAccepted,
				Binding: &Binding{
					BindingKey: request.Data.BindingKey,
					DeviceID:   "dev_01890f47-7a6b-7c4d-8e9f-0123456789ab",
					Entities:   []EntityBinding{{Key: "power", EntityID: testEntityID, Enabled: true}},
				},
			})
	})
	subscribe(natswire.OwnedMappingsWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[OwnedMappingPageRequest](
			validator, contractsv1.OwnedMappingsRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode owned mappings: %v", err)
			return
		}
		items := []OwnedMapping{}
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.OwnedMappingsResponseSchemaID, ownedMappingsResponse{Status: statusAccepted, Items: &items})
	})
	subscribe(natswire.EntityAvailabilityWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[entityAvailabilityRequest](
			validator, contractsv1.EntityAvailabilityRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode Entity availability: %v", err)
			return
		}
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.EntityAvailabilityResponseSchemaID, entityAvailabilityResponse{
				Status: statusAccepted, ReportedAt: nowString(), Count: len(request.Data.Entities),
			})
	})
	subscribe(natswire.EntityEnablementWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[EntityEnablementRequest](
			validator, contractsv1.EntityEnablementRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode Entity enablement: %v", err)
			return
		}
		enabled := request.Data.Enabled
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.EntityEnablementResponseSchemaID, EntityEnablementResponse{
				Status: statusAccepted, EntityID: request.Data.EntityID, Enabled: &enabled,
			})
	})
	subscribe(natswire.NotificationRegistrationWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[notificationRegistrationRequest](
			validator, contractsv1.NotificationRegistrationRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode notification registration: %v", err)
			return
		}
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.NotificationRegistrationResponseSchemaID, notificationRegistrationResponse{
				Status: statusAccepted, DestinationID: "ndst_01890f47-7a6b-7c4d-8e9f-0123456789ab",
			})
	})
	subscribe(natswire.FunctionRegistrationWildcard(), func(message *natsgo.Msg) {
		request, err := natswire.Decode[functionRegistrationRequest](
			validator, contractsv1.AdapterFunctionRegistrationRequestSchemaID, message.Data,
		)
		if err != nil {
			t.Errorf("decode function registration: %v", err)
			return
		}
		respondTestLifecycle(t, validator, message, request.ID, request.CorrelationID,
			contractsv1.AdapterFunctionRegistrationResponseSchemaID, functionRegistrationResponse{
				Status: statusAccepted, CatalogRevision: request.ID,
			})
	})
	if err := core.Flush(); err != nil {
		t.Fatal(err)
	}
}

// This test protects the Command handle span's outcome rules: a rejection keeps
// its code in error.type without failing the span, an expired Command does the
// same, and a discard fails the span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandHandleSpanOutcomes(t *testing.T) {
	recorder := installSpanRecorder(t)
	server := startServer(t, -1, t.TempDir())
	connection := connectNATS(t, server.ClientURL())
	validator := compileValidator(t)
	session := &Session{
		adapterID: "simulator", runtimeID: "run_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		connection: connection, validator: validator, logger: slog.New(slog.DiscardHandler),
	}
	ctx := testContext(t)

	rejected := runCommandHandle(ctx, t, recorder, session, deadlineAfter(time.Minute),
		func(_ context.Context, _ Command, responder Responder) error {
			return responder.Reject("upstream refused")
		}, nil)
	attributes := spanAttributes(rejected)
	if rejected.Status().Code != codes.Unset || attributes["error.type"] != "upstream_rejected" {
		t.Fatalf("rejection status = %v, attributes = %v", rejected.Status(), attributes)
	}
	if _, ok := attributes["hearth.outcome"]; ok {
		t.Fatalf("rejection recorded hearth.outcome: %v", attributes)
	}
	if attributes["hearth.command.id"] == "" || attributes["hearth.entity.id"] != testEntityID {
		t.Fatalf("rejection omitted canonical IDs: %v", attributes)
	}

	expired := runCommandHandle(ctx, t, recorder, session, deadlineAfter(-time.Second),
		func(context.Context, Command, Responder) error {
			t.Error("expired Command reached the handler")
			return nil
		}, nil)
	attributes = spanAttributes(expired)
	if expired.Status().Code != codes.Unset || attributes["error.type"] != "command_expired" {
		t.Fatalf("expiry status = %v, attributes = %v", expired.Status(), attributes)
	}
	if _, ok := attributes["hearth.outcome"]; ok {
		t.Fatalf("expiry recorded hearth.outcome: %v", attributes)
	}

	discarded := runCommandHandle(ctx, t, recorder, session, deadlineAfter(time.Minute),
		func(context.Context, Command, Responder) error {
			t.Error("invalid envelope reached the handler")
			return nil
		}, []byte(`{}`))
	attributes = spanAttributes(discarded)
	if discarded.Status().Code != codes.Error || attributes["error.type"] != "invalid_envelope" {
		t.Fatalf("discard status = %v, attributes = %v", discarded.Status(), attributes)
	}
}

func deadlineAfter(offset time.Duration) time.Time { return time.Now().Add(offset) }

// runCommandHandle runs one Command through handleCommand and returns the span
// it ends.
func runCommandHandle(
	ctx context.Context,
	t *testing.T,
	recorder *tracetest.SpanRecorder,
	session *Session,
	deadline time.Time,
	handler CommandHandler,
	payloadOverride []byte,
) sdktrace.ReadOnlySpan {
	t.Helper()
	subject, err := natswire.CommandSubject(session.adapterID, session.runtimeID, testEntityID, "set")
	if err != nil {
		t.Fatal(err)
	}
	payload := payloadOverride
	if payload == nil {
		payload, err = natswire.Encode(session.validator, contractsv1.CommandRequestSchemaID,
			natswire.Envelope[Command]{
				ID: mustID(t, "cmd"), Schema: contractsv1.CommandRequestSchemaID, EmittedAt: nowString(),
				CorrelationID: mustID(t, "cor"), Data: Command{
					EntityID: testEntityID, OperationName: "set",
					Parameters: json.RawMessage(`{"value":true}`),
					Deadline:   deadline.UTC().Format(time.RFC3339Nano),
				},
			})
		if err != nil {
			t.Fatal(err)
		}
	}
	session.handleCommand(ctx, &natsgo.Msg{
		Subject: subject, Reply: "_INBOX.test", Header: make(natsgo.Header), Data: payload,
	}, handler)
	return endedSpanNamed(t, recorder, "adapter.command.handle")
}

// This test protects publish failure visibility: a failed Observation or Entity
// Event publication carries the transport's fixed error.type and fails the span.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestPublishFailureSpansRecordTransportCode(t *testing.T) {
	recorder := installSpanRecorder(t)
	server := startServer(t, -1, t.TempDir())
	session := connectSession(t, server.ClientURL())
	permanent := errors.New("stream not found")

	session.jetstream = &sequenceJetStreamPublisher{errors: []error{permanent}}
	if _, err := session.PublishObservation(testContext(t), Observation{
		EntityID: testEntityID, Value: json.RawMessage(`true`), AdapterReceivedAt: nowString(),
	}); !errors.Is(err, permanent) {
		t.Fatalf("Observation publish error = %v", err)
	}
	observation := spanAttributes(endedSpanNamed(t, recorder, "adapter.observation.publish"))
	if observation["error.type"] != "request_failed" {
		t.Fatalf("Observation span attributes = %v", observation)
	}
	endedObservation := endedSpanNamed(t, recorder, "adapter.observation.publish")
	if endedObservation.Status().Code != codes.Error {
		t.Fatalf("Observation span status = %v, want Error", endedObservation.Status())
	}

	session.jetstream = &sequenceJetStreamPublisher{errors: []error{permanent}}
	if _, err := session.PublishEntityEvent(testContext(t), EntityEvent{
		EntityID: testEntityID, Name: testEntityEventName,
	}); !errors.Is(err, permanent) {
		t.Fatalf("Entity Event publish error = %v", err)
	}
	entityEvent := endedSpanNamed(t, recorder, "adapter.entity_event.publish")
	if entityEvent.Status().Code != codes.Error || spanAttributes(entityEvent)["error.type"] != "request_failed" {
		t.Fatalf("Entity Event span status = %v, attributes = %v",
			entityEvent.Status(), spanAttributes(entityEvent))
	}
}

// This test protects cancellation as a non-fault: a cancelled lifecycle request
// and a publish aborted by Session.Close end without error.type or Error status,
// while an attempt timeout is still a transport fault.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCancelledWorkDoesNotFaultSpans(t *testing.T) {
	recorder := installSpanRecorder(t)
	server := startServer(t, -1, t.TempDir())
	core := connectNATS(t, server.ClientURL())
	// Swallow these requests so cancellation and timeouts are observed instead
	// of NATS's no-responders error.
	for _, wildcard := range []string{
		natswire.RegistrationWildcard(), natswire.EntityEnablementWildcard(),
	} {
		if _, err := core.Subscribe(wildcard, func(*natsgo.Msg) {}); err != nil {
			t.Fatal(err)
		}
	}
	if err := core.Flush(); err != nil {
		t.Fatal(err)
	}
	session := connectSession(t, server.ClientURL())

	cancelled, cancel := context.WithCancel(testContext(t))
	cancel()
	if _, err := session.Register(cancelled, validRegistration("office-light")); !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled registration error = %v, want context.Canceled", err)
	}
	cancelledSpan := endedSpanNamed(t, recorder, string(natswire.AdapterRegistrationRequestSpan))
	if cancelledSpan.Status().Code != codes.Unset || spanAttributes(cancelledSpan)["error.type"] != "" {
		t.Fatalf("cancelled request status = %v, attributes = %v",
			cancelledSpan.Status(), spanAttributes(cancelledSpan))
	}

	timeoutContext, cancelTimeout := context.WithTimeout(testContext(t), 100*time.Millisecond)
	defer cancelTimeout()
	if _, err := session.SetEntityEnabled(timeoutContext, testEntityID, true); err == nil {
		t.Fatal("timed-out Entity enablement request succeeded")
	}
	timeoutSpan := endedSpanNamed(t, recorder, string(natswire.AdapterEntityEnablementRequestSpan))
	if timeoutSpan.Status().Code != codes.Error || timeoutSpan.Status().Description != "request_timeout" {
		t.Fatalf("attempt timeout status = %v, want error request_timeout", timeoutSpan.Status())
	}

	publisher := &cancellationAwareJetStreamPublisher{started: make(chan struct{})}
	session.jetstream = publisher
	publishDone := make(chan error, 1)
	go func() {
		_, err := session.PublishObservation(context.Background(), Observation{
			EntityID: testEntityID, Value: json.RawMessage(`true`), AdapterReceivedAt: nowString(),
		})
		publishDone <- err
	}()
	<-publisher.started
	if err := session.Close(); err != nil {
		t.Fatal(err)
	}
	if err := <-publishDone; !errors.Is(err, ErrClosed) && !errors.Is(err, context.Canceled) {
		t.Fatalf("publish aborted by Close error = %v", err)
	}
	publishSpan := endedSpanNamed(t, recorder, "adapter.observation.publish")
	if publishSpan.Status().Code != codes.Unset || spanAttributes(publishSpan)["error.type"] != "" {
		t.Fatalf("aborted publish status = %v, attributes = %v",
			publishSpan.Status(), spanAttributes(publishSpan))
	}
}

// This test protects the owner's context as the end of a Command-linked
// publication: when the Command's deadline ends a retrying publish, its owner
// ended the operation, so the span is not a transport fault.
//
//nolint:paralleltest // Replaces the process-wide TracerProvider.
func TestCommandDeadlineEndingPublishDoesNotFaultSpan(t *testing.T) {
	recorder := installSpanRecorder(t)
	server := startServer(t, -1, t.TempDir())
	session := connectSession(t, server.ClientURL())
	publisher := &alwaysFailingJetStreamPublisher{err: natsgo.ErrDisconnected}
	session.jetstream = publisher
	evidence := acceptedEvidence(t, session, time.Now().Add(150*time.Millisecond))
	if _, err := evidence.PublishObservation(context.Background(), Observation{
		EntityID: testEntityID, Value: json.RawMessage(`true`), AdapterReceivedAt: nowString(),
	}); !errors.Is(err, context.DeadlineExceeded) {
		t.Fatalf("publication error = %v, want the Command deadline", err)
	}
	if attempts := publisher.publishedAttempts(); attempts < 2 {
		t.Fatalf("publication attempts = %d, want retries before the Command deadline", attempts)
	}
	span := endedSpanNamed(t, recorder, "adapter.observation.publish")
	if span.Status().Code != codes.Unset || spanAttributes(span)["error.type"] != "" {
		t.Fatalf("owner-ended publish status = %v, attributes = %v",
			span.Status(), spanAttributes(span))
	}
}
