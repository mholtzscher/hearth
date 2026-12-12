package nats //nolint:testpackage // Tests exercise package-private relay, mapping and drain behavior.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"slices"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	platformoutbox "github.com/mholtzscher/hearth/internal/platform/outbox"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

// TestDeviceFactRelayPublishesPendingFactsInOutboxOrderWithStableWire proves the
// happy path end to end: one worker reads the outbox oldest-first, maps each
// typed fact to the exact subject and a schema-valid envelope whose emitted_at is
// the stored commit time, restores the persisted trace headers, stamps the
// stable Nats-Msg-Id and expected stream, and deletes each row only after the
// acknowledgement.
func TestDeviceFactRelayPublishesPendingFactsInOutboxOrderWithStableWire(t *testing.T) {
	t.Parallel()
	change := newDeviceFactChange()
	outbox := newFakeDeviceFactOutbox(change)
	publisher := newRecordingDeviceFactPublisher(change)
	validator := testDeviceFactValidator(t)
	entityID := mustEntityID(t)
	observedAt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

	first := testObservationFact(t, entityID, observedAt, `true`, devices.DispositionApplied)
	second := testObservationFact(t, entityID, observedAt.Add(time.Minute), `{"level":3}`, devices.DispositionUnchanged)
	event := testEntityEventFact(t, entityID, devices.EntityEventName("single_press"), observedAt.Add(2*time.Minute))
	outbox.enqueue(pendingFact(1, first), pendingFact(2, second), pendingFact(3, event))

	relay := startTestDeviceFactRelay(t, outbox, publisher, testDeviceFactRelayOptions())
	waitForDeviceFactCondition(t, change, func() bool { return len(outbox.deletedIDs()) == 3 })
	if !relay.Active() {
		t.Fatal("relay is not active after publishing")
	}

	records := publisher.recorded()
	if len(records) != 3 {
		t.Fatalf("publications = %d, want 3", len(records))
	}
	wantOrder := []string{string(first.ID), string(second.ID), string(event.ID)}
	for index, record := range records {
		if record.messageID != wantOrder[index] {
			t.Fatalf("publication %d message id = %q, want %q", index, record.messageID, wantOrder[index])
		}
	}
	if deleted := outbox.deletedIDs(); !slices.Equal(deleted, []devices.DeviceFactID{first.ID, second.ID, event.ID}) {
		t.Fatalf("deletions = %v, want enqueue order %v", deleted, wantOrder)
	}
	assertObservationDeviceFactMessage(t, validator, records[0], first)
	assertObservationDeviceFactMessage(t, validator, records[1], second)
	assertEntityEventDeviceFactMessage(t, validator, records[2], event)
}

// TestDeviceFactRelayRetriesTransientFailuresWithStableIdentityAndBytes proves a
// broker failure keeps the row and that every retry republishes the same
// identity, subject, trace headers and payload bytes, so the broker collapses a
// retry within its duplicate window and a reader can stay idempotent beyond it.
func TestDeviceFactRelayRetriesTransientFailuresWithStableIdentityAndBytes(t *testing.T) {
	t.Parallel()
	change := newDeviceFactChange()
	outbox := newFakeDeviceFactOutbox(change)
	publisher := newRecordingDeviceFactPublisher(change)
	fact := testObservationFact(t, mustEntityID(t), time.Now().UTC(), `"retry"`, devices.DispositionApplied)
	outbox.enqueue(pendingFact(1, fact))
	publisher.failNext(2)

	relay := startTestDeviceFactRelay(t, outbox, publisher, testDeviceFactRelayOptions())
	waitForDeviceFactCondition(t, change, func() bool { return len(outbox.deletedIDs()) == 1 && relay.Fault() == nil })

	if attempts := publisher.attemptCount(); attempts != 3 {
		t.Fatalf("publication attempts = %d, want 3", attempts)
	}
	if pending := outbox.pendingIDs(); len(pending) != 0 {
		t.Fatalf("pending facts after a successful retry = %v", pending)
	}
	if !relay.Active() || relay.Fault() != nil {
		t.Fatal("a transient broker failure faulted the relay")
	}
	records := publisher.recorded()
	for index, record := range records[1:] {
		if record.subject != records[0].subject ||
			record.messageID != records[0].messageID ||
			record.expectedStream != records[0].expectedStream ||
			record.traceparent != records[0].traceparent ||
			record.tracestate != records[0].tracestate ||
			!bytes.Equal(record.payload, records[0].payload) {
			t.Fatalf("retry %d changed the publication: %#v", index+1, record)
		}
	}
}

// TestDeviceFactRelayRetriesDeleteFailureWithoutDroppingTheFact proves a delete
// failure keeps the acknowledged row pending and that the retry republishes the
// identical bytes before deleting it.
func TestDeviceFactRelayRetriesDeleteFailureWithoutDroppingTheFact(t *testing.T) {
	t.Parallel()
	change := newDeviceFactChange()
	outbox := newFakeDeviceFactOutbox(change)
	publisher := newRecordingDeviceFactPublisher(change)
	fact := testObservationFact(t, mustEntityID(t), time.Now().UTC(), `false`, devices.DispositionApplied)
	outbox.enqueue(pendingFact(1, fact))
	outbox.failDeletes(1)

	startTestDeviceFactRelay(t, outbox, publisher, testDeviceFactRelayOptions())
	waitForDeviceFactCondition(t, change, func() bool { return len(outbox.deletedIDs()) == 1 })

	if attempts := publisher.attemptCount(); attempts != 2 {
		t.Fatalf("publication attempts = %d, want the rejected delete to republish once", attempts)
	}
	records := publisher.recorded()
	if !bytes.Equal(records[0].payload, records[1].payload) || records[0].messageID != records[1].messageID {
		t.Fatal("the retry after a delete failure changed the publication")
	}
}

// TestDeviceFactRelayFaultsOnPoisonFactAndPreservesTheRow proves a deterministic
// mapping, subject or schema failure never loses durable evidence: nothing is
// published, nothing is deleted, the relay stops, Active fails and Drain reports
// the poison row.
//
//nolint:gocognit // The table asserts one identical fault contract for three deterministic failure classes.
func TestDeviceFactRelayFaultsOnPoisonFactAndPreservesTheRow(t *testing.T) {
	t.Parallel()
	observedAt := time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)
	tests := []struct {
		name   string
		poison func(t *testing.T) devices.ObservationFact
		stage  string
		code   string
	}{
		{
			name: "subject invalid",
			poison: func(t *testing.T) devices.ObservationFact {
				t.Helper()
				return testObservationFact(
					t, devices.EntityID("not-a-canonical-entity"), observedAt, `true`, devices.DispositionApplied,
				)
			},
			stage: deviceFactStageMap,
			code:  deviceFactCodeSubjectInvalid,
		},
		{
			name: "stored fact invalid",
			poison: func(t *testing.T) devices.ObservationFact {
				t.Helper()
				fact := testObservationFact(t, mustEntityID(t), observedAt, `true`, devices.DispositionApplied)
				fact.CreatedAt = time.Time{}
				return fact
			},
			stage: deviceFactStageMap,
			code:  deviceFactCodeFactInvalid,
		},
		{
			name: "schema invalid",
			poison: func(t *testing.T) devices.ObservationFact {
				t.Helper()
				return testObservationFact(t, mustEntityID(t), observedAt, `not-json`, devices.DispositionApplied)
			},
			stage: deviceFactStageEncode,
			code:  deviceFactCodeEncodeFailed,
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			change := newDeviceFactChange()
			outbox := newFakeDeviceFactOutbox(change)
			publisher := newRecordingDeviceFactPublisher(change)
			logs, logger := newTestLogSink()
			poison := test.poison(t)
			healthy := testObservationFact(t, mustEntityID(t), observedAt, `true`, devices.DispositionApplied)
			outbox.enqueue(pendingFact(1, poison), pendingFact(2, healthy))

			relay, err := startDeviceFactRelay(
				outbox, testDeviceFactValidator(t), logger, publisher, testDeviceFactRelayOptions(),
			)
			if err != nil {
				t.Fatal(err)
			}
			select {
			case <-relay.Closed():
			case <-time.After(testFactLiveness):
				t.Fatal("relay did not stop after a poison fact")
			}
			if relay.Active() {
				t.Fatal("relay is active after a poison fact")
			}
			if attempts := publisher.attemptCount(); attempts != 0 {
				t.Fatalf("a poison fact was published %d times", attempts)
			}
			if deletions := outbox.deletedIDs(); len(deletions) != 0 {
				t.Fatalf("a poison fact was deleted: %v", deletions)
			}
			if pending := outbox.pendingIDs(); len(pending) != 2 {
				t.Fatalf("poison path dropped durable rows: %v", pending)
			}

			drainErr := relay.Drain(context.Background())
			var poisonErr *deviceFactPoisonError
			if !errors.As(drainErr, &poisonErr) {
				t.Fatalf("drain error = %v, want the poison error", drainErr)
			}
			if poisonErr.stage != test.stage || poisonErr.code != test.code {
				t.Fatalf("poison error = %#v, want stage %s code %s", poisonErr, test.stage, test.code)
			}
			poisonLogs := logEvents(logs.records(t), deviceFactEventPoison)
			if len(poisonLogs) != 1 {
				t.Fatalf("poison diagnostics = %d, want 1:\n%s", len(poisonLogs), logs.output())
			}
			if poisonLogs[0]["stage"] != test.stage ||
				poisonLogs[0]["error_code"] != test.code ||
				poisonLogs[0]["fact_id"] != string(poison.ID) ||
				poisonLogs[0]["family"] != string(devices.DeviceFactFamilyObservation) ||
				poisonLogs[0]["observation_id"] != string(poison.ObservationID) ||
				poisonLogs[0]["level"] != "ERROR" {
				t.Fatalf("poison diagnostic = %#v", poisonLogs[0])
			}
		})
	}
}

// TestDeviceFactRelayWakesOnNotifierWithoutPolling proves the notifier is the
// low-latency path: with a one-hour poll interval, only the wake can publish a
// fact committed after the relay went idle.
func TestDeviceFactRelayWakesOnNotifierWithoutPolling(t *testing.T) {
	t.Parallel()
	change := newDeviceFactChange()
	outbox := newFakeDeviceFactOutbox(change)
	publisher := newRecordingDeviceFactPublisher(change)
	relay := startTestDeviceFactRelay(t, outbox, publisher, testDeviceFactRelayOptions())
	waitForDeviceFactCondition(t, change, func() bool { return outbox.listCount() >= 1 })

	outbox.enqueue(pendingFact(1, testObservationFact(
		t, mustEntityID(t), time.Now().UTC(), `true`, devices.DispositionApplied,
	)))
	relay.NotifyPendingDeviceFacts()
	waitForDeviceFactCondition(t, change, func() bool { return len(outbox.deletedIDs()) == 1 })
}

// TestDeviceFactRelayRetriesOutboxReadFailure proves a durable read failure keeps
// every row and is retried with the fixed backoff instead of being treated as an
// empty outbox that has nothing left to publish. It also proves an ordinary read
// failure is not poison: the relay keeps running, and successful delivery clears
// the recoverable fault.
func TestDeviceFactRelayRetriesOutboxReadFailure(t *testing.T) {
	t.Parallel()
	change := newDeviceFactChange()
	outbox := newFakeDeviceFactOutbox(change)
	publisher := newRecordingDeviceFactPublisher(change)
	outbox.enqueue(pendingFact(1, testObservationFact(
		t, mustEntityID(t), time.Now().UTC(), `true`, devices.DispositionApplied,
	)))
	outbox.failLists(2)

	logs, logger := newTestLogSink()
	relay, err := startDeviceFactRelay(
		outbox, testDeviceFactValidator(t), logger, publisher, testDeviceFactRelayOptions(),
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = relay.Stop(context.Background()) })
	waitForDeviceFactCondition(t, change, func() bool { return len(outbox.deletedIDs()) == 1 && relay.Fault() == nil })
	if lists := outbox.listCount(); lists < 3 {
		t.Fatalf("outbox reads = %d, want the failed reads retried", lists)
	}
	if !relay.Active() {
		t.Fatal("relay is inactive after a transient read failure")
	}
	if fault := relay.Fault(); fault != nil {
		t.Fatalf("transient read failure faulted the relay: %v", fault)
	}
	retries := logEvents(logs.records(t), deviceFactEventRetry)
	if len(retries) != 2 {
		t.Fatalf("retry diagnostics = %d, want 2:\n%s", len(retries), logs.output())
	}
	for _, retry := range retries {
		if retry["level"] != "WARN" || retry["stage"] != "list" || retry["error_code"] != "list_failed" {
			t.Fatalf("read retry diagnostic = %#v", retry)
		}
		for _, key := range []string{"family", "fact_id", "observation_id", "event_id", "source_id"} {
			if _, present := retry[key]; present {
				t.Errorf("read retry included %s: %#v", key, retry)
			}
		}
	}
}

// TestDeviceFactRelayDrainPublishesPendingRows proves Drain is not a discard: it
// wakes the original worker to publish pending rows with the same stable mapping.
func TestDeviceFactRelayDrainPublishesPendingRows(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		change := newDeviceFactChange()
		outbox := newFakeDeviceFactOutbox(change)
		publisher := newRecordingDeviceFactPublisher(change)
		fact := testObservationFact(t, mustEntityID(t), time.Now().UTC(), `true`, devices.DispositionApplied)
		outbox.enqueue(pendingFact(1, fact))
		options := testDeviceFactRelayOptions()
		// Drain must wake the original worker from backoff, without taking over
		// publication or waiting for the retry interval.
		options.RetryBackoff = time.Hour
		publisher.failNext(1)

		relay := startTestDeviceFactRelay(t, outbox, publisher, options)
		synctest.Wait()
		if publisher.attemptCount() != 1 || relay.Fault() == nil {
			t.Fatal("relay did not enter retry backoff after the first publication")
		}

		drainContext, cancelDrain := context.WithTimeout(context.Background(), testFactLiveness)
		defer cancelDrain()
		if err := relay.Drain(drainContext); err != nil {
			t.Fatal(err)
		}
		if attempts := publisher.attemptCount(); attempts != 2 {
			t.Fatalf("publication attempts = %d, want the drain to publish once", attempts)
		}
		if deleted := outbox.deletedIDs(); !slices.Equal(deleted, []devices.DeviceFactID{fact.ID}) {
			t.Fatalf("deletions after drain = %v", deleted)
		}
		select {
		case <-relay.Closed():
		default:
			t.Fatal("relay worker did not stop after drain")
		}
		if relay.Active() {
			t.Fatal("relay is active after drain")
		}
	})
}

func TestDeviceFactRelayValidatesDependencies(t *testing.T) {
	t.Parallel()
	validator := testDeviceFactValidator(t)
	outbox := newFakeDeviceFactOutbox(newDeviceFactChange())
	publisher := newRecordingDeviceFactPublisher(newDeviceFactChange())
	options := platformoutbox.DefaultTiming()

	if _, err := StartDeviceFactRelay(nil, outbox, validator, nil); err == nil {
		t.Fatal("relay accepted a nil JetStream context")
	}
	if _, err := startDeviceFactRelay(nil, validator, discardLogger(), publisher, options); err == nil {
		t.Fatal("relay accepted a nil outbox")
	}
	if _, err := startDeviceFactRelay(outbox, nil, discardLogger(), publisher, options); err == nil {
		t.Fatal("relay accepted a nil validator")
	}
}

// assertObservationDeviceFactMessage proves one published Observation message
// carries the canonical subject, the restored trace context, the stable
// identity headers and a schema-valid envelope built from the stored row.
func assertObservationDeviceFactMessage(
	t *testing.T,
	validator *contractsv1.Validator,
	record recordedDeviceFactMessage,
	fact devices.ObservationFact,
) {
	t.Helper()
	wantSubject, subjectErr := natswire.ObservationFactSubject(string(fact.EntityID), string(fact.Disposition))
	if subjectErr != nil {
		t.Fatal(subjectErr)
	}
	if record.subject != wantSubject {
		t.Fatalf("subject = %q, want %q", record.subject, wantSubject)
	}
	if record.expectedStream != DeviceFactStreamName {
		t.Fatalf("expected stream = %q, want %q", record.expectedStream, DeviceFactStreamName)
	}
	if record.traceparent != fact.Trace.Traceparent || record.tracestate != fact.Trace.Tracestate {
		t.Fatalf("trace headers = %q/%q, want %q/%q",
			record.traceparent, record.tracestate, fact.Trace.Traceparent, fact.Trace.Tracestate)
	}
	envelope := decodeTestFactEnvelope(t, validator, contractsv1.ObservationFactSchemaID, record.payload)
	if envelope.ID != string(fact.ID) || envelope.Schema != contractsv1.ObservationFactSchemaID {
		t.Fatalf("envelope identity = %#v", envelope)
	}
	if envelope.EmittedAt != fact.CreatedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("envelope emitted_at = %q, want the stored commit time", envelope.EmittedAt)
	}
	if envelope.CorrelationID != string(fact.CorrelationID) {
		t.Fatalf("envelope correlation = %q", envelope.CorrelationID)
	}
	if envelope.CausationID == nil || *envelope.CausationID != string(fact.ObservationID) {
		t.Fatalf("envelope causation = %v", envelope.CausationID)
	}
	var data observationFactData
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.ObservationID != string(fact.ObservationID) ||
		data.EntityID != string(fact.EntityID) ||
		data.Disposition != string(fact.Disposition) ||
		string(data.Value) != string(fact.Value) ||
		string(data.PreviousValue) != string(fact.PreviousValue) ||
		data.AdapterReceivedAt != fact.AdapterReceivedAt.UTC().Format(time.RFC3339Nano) ||
		data.ObservedAt != fact.ObservedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("observation fact data = %#v", data)
	}
	if len(fact.PreviousValue) == 0 && data.PreviousValue != nil {
		t.Fatalf("absent previous_value encoded as %s", data.PreviousValue)
	}
	if fact.SourceUpdatedAt == nil || data.SourceUpdatedAt == nil ||
		*data.SourceUpdatedAt != fact.SourceUpdatedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("observation source_updated_at = %v", data.SourceUpdatedAt)
	}
}

// assertEntityEventDeviceFactMessage proves one published Entity Event message
// carries its canonical subject and a schema-valid envelope built from the
// stored row.
func assertEntityEventDeviceFactMessage(
	t *testing.T,
	validator *contractsv1.Validator,
	record recordedDeviceFactMessage,
	fact devices.EntityEventFact,
) {
	t.Helper()
	wantSubject, subjectErr := natswire.EntityEventFactSubject(string(fact.EntityID), string(fact.Name))
	if subjectErr != nil {
		t.Fatal(subjectErr)
	}
	if record.subject != wantSubject {
		t.Fatalf("subject = %q, want %q", record.subject, wantSubject)
	}
	if record.traceparent != fact.Trace.Traceparent || record.tracestate != fact.Trace.Tracestate {
		t.Fatalf("trace headers = %q/%q", record.traceparent, record.tracestate)
	}
	envelope := decodeTestFactEnvelope(t, validator, contractsv1.EntityEventFactSchemaID, record.payload)
	if envelope.ID != string(fact.ID) ||
		envelope.Schema != contractsv1.EntityEventFactSchemaID ||
		envelope.EmittedAt != fact.CreatedAt.UTC().Format(time.RFC3339Nano) ||
		envelope.CorrelationID != string(fact.CorrelationID) {
		t.Fatalf("entity event envelope = %#v", envelope)
	}
	if envelope.CausationID == nil || *envelope.CausationID != string(fact.EventID) {
		t.Fatalf("entity event causation = %v", envelope.CausationID)
	}
	var data entityEventFactData
	if err := json.Unmarshal(envelope.Data, &data); err != nil {
		t.Fatal(err)
	}
	if data.EventID != string(fact.EventID) ||
		data.EntityID != string(fact.EntityID) ||
		data.Name != string(fact.Name) ||
		data.ReportedAt != fact.ReportedAt.UTC().Format(time.RFC3339Nano) ||
		data.ReceivedAt != fact.ReceivedAt.UTC().Format(time.RFC3339Nano) ||
		data.RecordedAt != fact.RecordedAt.UTC().Format(time.RFC3339Nano) {
		t.Fatalf("entity event data = %#v", data)
	}
}
