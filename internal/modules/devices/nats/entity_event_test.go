package nats //nolint:testpackage // Tests exercise package-private NATS wire behavior and fixtures.

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const (
	testEntityEventID = "evt_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	testOtherEntityID = "ent_01890f47-7a6b-7c4d-8e9f-0123456789ac"
)

type testEntityEventRecorder struct {
	mutex  sync.Mutex
	events []devices.EntityEvent
	result devices.EntityEventRecordResult
	err    error
}

func (recorder *testEntityEventRecorder) RecordEntityEvent(
	_ context.Context,
	_ string,
	_ adapters.RuntimeID,
	event devices.EntityEvent,
	_ time.Time,
) (devices.EntityEventRecordResult, error) {
	recorder.mutex.Lock()
	recorder.events = append(recorder.events, event)
	recorder.mutex.Unlock()
	return recorder.result, recorder.err
}

func (recorder *testEntityEventRecorder) recorded() []devices.EntityEvent {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]devices.EntityEvent(nil), recorder.events...)
}

// gatedEntityEventRecorder blocks inside the record call so a test can prove
// JetStream acknowledgement waits for the commit.
type gatedEntityEventRecorder struct {
	inner   EntityEventRecorder
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (recorder *gatedEntityEventRecorder) RecordEntityEvent(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	event devices.EntityEvent,
	receivedAt time.Time,
) (devices.EntityEventRecordResult, error) {
	recorder.once.Do(func() { close(recorder.entered) })
	<-recorder.release
	return recorder.inner.RecordEntityEvent(ctx, adapterID, runtimeID, event, receivedAt)
}

// committedEntityEventRecorder commits the row and then blocks, so a test can
// prove acknowledgement follows the commit rather than the call boundary.
type committedEntityEventRecorder struct {
	inner   EntityEventRecorder
	entered chan struct{}
	release chan struct{}
	once    sync.Once
}

func (recorder *committedEntityEventRecorder) RecordEntityEvent(
	ctx context.Context,
	adapterID string,
	runtimeID adapters.RuntimeID,
	event devices.EntityEvent,
	receivedAt time.Time,
) (devices.EntityEventRecordResult, error) {
	result, err := recorder.inner.RecordEntityEvent(ctx, adapterID, runtimeID, event, receivedAt)
	recorder.once.Do(func() { close(recorder.entered) })
	<-recorder.release
	return result, err
}

// entityEventRecordFailures returns the record-failure diagnostics of one
// report identity, so a test can count its redeliveries.
func entityEventRecordFailures(
	t *testing.T,
	logs *lockedTestLogWriter,
	eventID string,
) []map[string]any {
	t.Helper()
	var failures []map[string]any
	for _, failure := range logEvents(logs.records(t), "entity_event.processing_failed") {
		if failure["entity_event_id"] == eventID {
			failures = append(failures, failure)
		}
	}
	return failures
}

// assertSafeRecordFailures fails if a record-failure diagnostic lacks its safe
// structured classification or carries raw subject or error text.
func assertSafeRecordFailures(t *testing.T, failures []map[string]any) {
	t.Helper()
	for _, failure := range failures {
		if failure["stage"] != "record" || failure["error_code"] != "record_failed" {
			t.Fatalf("failed record diagnostic = %#v", failure)
		}
		for _, key := range []string{"subject", "error"} {
			if _, present := failure[key]; present {
				t.Fatalf("failed record diagnostic logs unsafe %q (record = %#v)", key, failure)
			}
		}
	}
}

type storedEntityEventRow struct {
	disposition string
	rejection   string
	recordedAt  string
}

func entityEventValidator(t *testing.T) *contractsv1.Validator {
	t.Helper()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return validator
}

func entityEventEnvelope(
	t *testing.T,
	eventID string,
	entityID devices.EntityID,
	name string,
	emittedAt time.Time,
) []byte {
	t.Helper()
	payload, err := natswire.Encode(entityEventValidator(t), contractsv1.EntityEventSchemaID,
		natswire.Envelope[entityEvent]{
			ID: eventID, Schema: contractsv1.EntityEventSchemaID,
			EmittedAt:     emittedAt.UTC().Format(time.RFC3339Nano),
			CorrelationID: testCorrelationID,
			Data:          entityEvent{EntityID: string(entityID), Name: name},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	return payload
}

func mustEntityEventSubject(t *testing.T, entityID devices.EntityID) string {
	t.Helper()
	subject, err := natswire.EntityEventSubject("simulator", testRuntimeID, string(entityID))
	if err != nil {
		t.Fatal(err)
	}
	return subject
}

// newEntityEventTestMessage builds one JetStream message whose MsgId header
// agrees with its envelope, exactly as the SDK publishes it. Tests that need a
// mismatch or a missing header publish raw messages instead.
func newEntityEventTestMessage(
	t *testing.T,
	entityID devices.EntityID,
	payload []byte,
	ackErr error,
) *ackOrderingTestMessage {
	t.Helper()
	envelope, err := natswire.Decode[entityEvent](
		entityEventValidator(t), contractsv1.EntityEventSchemaID, payload,
	)
	if err != nil {
		t.Fatal(err)
	}
	headers := natsgo.Header{natsgo.MsgIdHdr: []string{envelope.ID}}
	natswire.InjectTrace(testTraceContext(t), headers)
	return &ackOrderingTestMessage{
		metadata: &jetstream.MsgMetadata{
			Sequence:  jetstream.SequencePair{Stream: 4},
			Timestamp: time.Now().UTC(),
		},
		data:    payload,
		headers: headers,
		subject: mustEntityEventSubject(t, entityID),
		acked:   make(chan struct{}),
		ackErr:  ackErr,
	}
}

func newEntityEventID(t *testing.T) string {
	t.Helper()
	id, err := devices.NewEntityEventID()
	if err != nil {
		t.Fatal(err)
	}
	return string(id)
}

// This test protects wire identity mapping and fails if a non-canonical ID
// becomes trusted domain input.
func TestDomainEntityEventRequiresCanonicalIdentities(t *testing.T) {
	t.Parallel()
	emittedAt := time.Now().UTC()
	valid := natswire.Envelope[entityEvent]{
		ID: testEntityEventID, CorrelationID: testCorrelationID,
		Data: entityEvent{EntityID: testEntityID, Name: "single_press"},
	}
	trace := devices.DeviceFactTraceContext{Traceparent: testFactTraceparent, Tracestate: testFactTracestate}
	mapped, err := domainEntityEvent(valid, emittedAt, trace)
	if err != nil {
		t.Fatal(err)
	}
	if mapped.ID != devices.EntityEventID(testEntityEventID) ||
		mapped.EntityID != devices.EntityID(testEntityID) ||
		mapped.Name != devices.EntityEventName("single_press") ||
		mapped.CorrelationID != devices.CorrelationID(testCorrelationID) ||
		!mapped.EmittedAt.Equal(emittedAt) ||
		mapped.Trace != trace {
		t.Fatalf("mapped event = %#v", mapped)
	}

	invalid := []struct {
		name   string
		mutate func(*natswire.Envelope[entityEvent])
	}{
		{"event ID", func(envelope *natswire.Envelope[entityEvent]) { envelope.ID = "evt_nope" }},
		{"entity ID", func(envelope *natswire.Envelope[entityEvent]) { envelope.Data.EntityID = "nope" }},
		{"correlation", func(envelope *natswire.Envelope[entityEvent]) { envelope.CorrelationID = "cor_nope" }},
	}
	for _, test := range invalid {
		envelope := valid
		test.mutate(&envelope)
		if _, mappingErr := domainEntityEvent(
			envelope, emittedAt, devices.DeviceFactTraceContext{},
		); mappingErr == nil {
			t.Fatalf("%s mapping error = nil, want validation failure", test.name)
		}
	}
}

const privateEventName = "private_button_press"

// A failed Term must report both failures without exposing private input.
func TestEntityEventHandlerLogsFailedTerm(t *testing.T) {
	t.Parallel()
	validator := entityEventValidator(t)
	logs, logger := newTestLogSink()
	const descriptorError = "private_descriptor_error"
	recorder := &testEntityEventRecorder{
		err: fmt.Errorf("%s: %w", descriptorError, devices.ErrEntityEventDescriptorCorrupt),
	}
	message := newEntityEventTestMessage(
		t, testEntityID,
		entityEventEnvelope(t, testEntityEventID, testEntityID, privateEventName, time.Now().UTC()),
		nil,
	)
	message.termErr = errors.New("private_term_error")
	handleEntityEventMessage(context.Background(), message, validator, recorder, logger)
	if got := message.ackCount(); got != 0 {
		t.Fatalf("Ack calls after a failed Term = %d, want 0", got)
	}
	if got := message.termCount(); got != 1 {
		t.Fatalf("Term calls = %d, want 1", got)
	}
	if got := message.nakWithDelayCount(); got != 0 {
		t.Fatalf("delayed Nak calls after a failed Term = %d, want 0", got)
	}
	if got := message.plainNakCount(); got != 0 {
		t.Fatalf("immediate Nak calls after a failed Term = %d, want 0", got)
	}
	assertEntityEventSettlementFailure(t, logs, "term", "term_failed",
		descriptorError, devices.ErrEntityEventDescriptorCorrupt.Error(), message.termErr.Error())
}

// A transient failure requests only a delayed Nak, even if the Nak fails.
func TestEntityEventHandlerDelaysFailedRecordAndLogsFailedNak(t *testing.T) {
	t.Parallel()
	validator := entityEventValidator(t)
	logs, logger := newTestLogSink()
	recorder := &testEntityEventRecorder{err: errors.New("private_storage_error")}
	message := newEntityEventTestMessage(
		t, testEntityID,
		entityEventEnvelope(t, testEntityEventID, testEntityID, privateEventName, time.Now().UTC()),
		nil,
	)
	message.nakErr = errors.New("private_nak_error")
	handleEntityEventMessage(context.Background(), message, validator, recorder, logger)
	if got := message.ackCount(); got != 0 {
		t.Fatalf("Ack calls for a failed record = %d, want 0", got)
	}
	if got := message.termCount(); got != 0 {
		t.Fatalf("Term calls for a transient failure = %d, want 0", got)
	}
	if got := message.plainNakCount(); got != 0 {
		t.Fatalf("immediate Nak calls for a failed record = %d, want 0", got)
	}
	if got := message.nakWithDelayCount(); got != 1 {
		t.Fatalf("delayed Nak calls for a failed record = %d, want 1", got)
	}
	if got := message.nakDelayRequested(); got != EntityEventRedeliveryDelay {
		t.Fatalf("redelivery delay = %v, want %v", got, EntityEventRedeliveryDelay)
	}
	assertEntityEventSettlementFailure(t, logs, "nak", "nak_failed", recorder.err.Error(), message.nakErr.Error())
}

// This test protects prompt acknowledgement and fails if a slow log
// destination delays the Ack for a committed Entity Event, or if the committed
// disposition diagnostic is lost.
func TestEntityEventHandlerAcknowledgesBeforeRecordedLogsUnderBlockedWriter(t *testing.T) {
	t.Parallel()
	validator := entityEventValidator(t)
	message := newEntityEventTestMessage(
		t, testEntityID,
		entityEventEnvelope(t, testEntityEventID, testEntityID, "single_press", time.Now().UTC()),
		nil,
	)
	recorder := &testEntityEventRecorder{
		result: devices.EntityEventRecordResult{Outcome: devices.EntityEventOutcomeAccepted},
	}
	logs, logger, entered, release := newBlockingObservationSink()

	finished := make(chan struct{})
	go func() {
		defer close(finished)
		handleEntityEventMessage(
			context.Background(), message, validator, recorder, logger,
		)
	}()
	select {
	case <-message.acked:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("Ack was not attempted while recorded diagnostics were blocked")
	}
	select {
	case <-entered:
	case <-time.After(3 * time.Second):
		close(release)
		t.Fatal("blocked recorded diagnostic was never attempted")
	}
	close(release)
	select {
	case <-finished:
	case <-time.After(3 * time.Second):
		t.Fatal("handler did not finish after the log writer was released")
	}
	if got := message.ackCount(); got != 1 {
		t.Fatalf("Ack calls = %d, want 1", got)
	}
	if events := recorder.recorded(); len(events) != 1 || events[0].ID != testEntityEventID {
		t.Fatalf("recorded events = %#v, want one accepted report", events)
	}
	recorded := logEvents(logs.records(t), "entity_event.recorded")
	if len(recorded) != 1 || recorded[0]["outcome"] != "accepted" {
		t.Fatalf("entity_event.recorded events = %d, want 1:\n%s", len(recorded), logs.output())
	}
}

func assertEntityEventSettlementFailure(
	t *testing.T,
	logs *lockedTestLogWriter,
	stage, code string,
	privateErrors ...string,
) {
	t.Helper()
	output := logs.output()
	for _, private := range append(privateErrors, privateEventName, mustEntityEventSubject(t, testEntityID)) {
		if strings.Contains(output, private) {
			t.Fatalf("diagnostics exposed %q:\n%s", private, output)
		}
	}
	failures := logEvents(logs.records(t), "entity_event.processing_failed")
	if len(failures) != 2 {
		t.Fatalf("entity_event.processing_failed events = %d, want 2:\n%s", len(failures), logs.output())
	}
	want := map[string]string{"record": "record_failed", stage: code}
	for _, failure := range failures {
		gotStage, _ := failure["stage"].(string)
		wantCode, ok := want[gotStage]
		if !ok || failure["error_code"] != wantCode ||
			failure["level"] != "ERROR" || failure["entity_event_id"] != testEntityEventID {
			t.Fatalf("unexpected failure diagnostic = %#v, remaining stages = %v", failure, want)
		}
		delete(want, gotStage)
		for _, key := range []string{"subject", "error"} {
			if _, present := failure[key]; present {
				t.Fatalf("failure logs unsafe %q (record = %#v)", key, failure)
			}
		}
	}
}
