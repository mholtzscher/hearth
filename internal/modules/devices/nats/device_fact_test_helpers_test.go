package nats //nolint:testpackage // Tests exercise package-private relay, mapping and stream behavior.

import (
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"sync"
	"testing"
	"time"

	natsgo "github.com/nats-io/nats.go"
	"github.com/nats-io/nats.go/jetstream"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/outbox"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
)

const (
	testFactTraceparent = "00-4bf92f3577b34da6a3ce929d0e0e4736-00f067aa0ba902b7-01"
	testFactTracestate  = "hearth=core,device=b0"
	// testFactLiveness bounds every relay wait. It is long enough that a healthy
	// relay always wins the race and short enough to fail a hung one.
	testFactLiveness = 5 * time.Second
)

// deviceFactChange is a broadcast latch shared by a test's outbox and publisher.
// Every observed state change closes the current channel and installs a fresh
// one, so a waiter that captures the channel before re-checking its condition can
// never miss a change and never has to sleep to make progress.
type deviceFactChange struct {
	mutex   sync.Mutex
	current chan struct{}
}

func newDeviceFactChange() *deviceFactChange {
	return &deviceFactChange{current: make(chan struct{})}
}

func (change *deviceFactChange) signal() {
	change.mutex.Lock()
	defer change.mutex.Unlock()
	close(change.current)
	change.current = make(chan struct{})
}

func (change *deviceFactChange) wait() <-chan struct{} {
	change.mutex.Lock()
	defer change.mutex.Unlock()
	return change.current
}

// waitForDeviceFactCondition blocks until condition returns true or the liveness
// budget expires. It re-checks after every change signal, so it is a bounded
// liveness wait rather than a correctness oracle backed by a sleep.
func waitForDeviceFactCondition(t *testing.T, change *deviceFactChange, condition func() bool) {
	t.Helper()
	timer := time.NewTimer(testFactLiveness)
	defer timer.Stop()
	for {
		observed := change.wait()
		if condition() {
			return
		}
		select {
		case <-observed:
		case <-timer.C:
			t.Fatal("timed out waiting for device fact relay state")
		}
	}
}

// fakeDeviceFactOutbox is a deterministic in-memory outbox. A test seeds pending
// facts, observes the exact deletions the relay performed and can fail reads or
// deletes for a bounded number of calls.
type fakeDeviceFactOutbox struct {
	change       *deviceFactChange
	mutex        sync.Mutex
	pending      []devices.PendingDeviceFact
	listFailures int
	deleteFails  int
	lists        int
	deletions    []devices.DeviceFactID
}

func newFakeDeviceFactOutbox(change *deviceFactChange) *fakeDeviceFactOutbox {
	return &fakeDeviceFactOutbox{change: change}
}

func (outbox *fakeDeviceFactOutbox) enqueue(facts ...devices.PendingDeviceFact) {
	outbox.mutex.Lock()
	outbox.pending = append(outbox.pending, facts...)
	outbox.mutex.Unlock()
	outbox.change.signal()
}

func (outbox *fakeDeviceFactOutbox) ListPendingDeviceFacts(
	_ context.Context,
	limit int,
) ([]devices.PendingDeviceFact, error) {
	outbox.mutex.Lock()
	outbox.lists++
	if outbox.listFailures > 0 {
		outbox.listFailures--
		outbox.mutex.Unlock()
		return nil, errors.New("device fact outbox read failed")
	}
	if limit > len(outbox.pending) {
		limit = len(outbox.pending)
	}
	listed := make([]devices.PendingDeviceFact, limit)
	copy(listed, outbox.pending[:limit])
	outbox.mutex.Unlock()
	outbox.change.signal()
	return listed, nil
}

func (outbox *fakeDeviceFactOutbox) DeleteDeviceFact(_ context.Context, factID devices.DeviceFactID) error {
	outbox.mutex.Lock()
	if outbox.deleteFails > 0 {
		outbox.deleteFails--
		outbox.mutex.Unlock()
		return errors.New("device fact outbox delete failed")
	}
	for index, item := range outbox.pending {
		if pendingFactID(item.Fact) != factID {
			continue
		}
		outbox.pending = append(outbox.pending[:index], outbox.pending[index+1:]...)
		outbox.deletions = append(outbox.deletions, factID)
		outbox.mutex.Unlock()
		outbox.change.signal()
		return nil
	}
	outbox.mutex.Unlock()
	return nil
}

func (outbox *fakeDeviceFactOutbox) failLists(count int) {
	outbox.mutex.Lock()
	defer outbox.mutex.Unlock()
	outbox.listFailures = count
}

func (outbox *fakeDeviceFactOutbox) failDeletes(count int) {
	outbox.mutex.Lock()
	defer outbox.mutex.Unlock()
	outbox.deleteFails = count
}

func (outbox *fakeDeviceFactOutbox) listCount() int {
	outbox.mutex.Lock()
	defer outbox.mutex.Unlock()
	return outbox.lists
}

func (outbox *fakeDeviceFactOutbox) deletedIDs() []devices.DeviceFactID {
	outbox.mutex.Lock()
	defer outbox.mutex.Unlock()
	return append([]devices.DeviceFactID(nil), outbox.deletions...)
}

func (outbox *fakeDeviceFactOutbox) pendingIDs() []devices.DeviceFactID {
	outbox.mutex.Lock()
	defer outbox.mutex.Unlock()
	identities := make([]devices.DeviceFactID, 0, len(outbox.pending))
	for _, item := range outbox.pending {
		identities = append(identities, pendingFactID(item.Fact))
	}
	return identities
}

// recordingDeviceFactPublisher captures every publication and can fail, mark a
// duplicate, or block one publication until the test releases it.
type recordingDeviceFactPublisher struct {
	change    *deviceFactChange
	mutex     sync.Mutex
	attempts  int
	records   []recordedDeviceFactMessage
	failures  int
	failAll   bool
	duplicate bool
	ackStream string
	block     chan struct{}
	blocked   bool
}

type recordedDeviceFactMessage struct {
	subject        string
	messageID      string
	expectedStream string
	traceparent    string
	tracestate     string
	payload        []byte
}

func newRecordingDeviceFactPublisher(change *deviceFactChange) *recordingDeviceFactPublisher {
	return &recordingDeviceFactPublisher{change: change}
}

func (publisher *recordingDeviceFactPublisher) PublishMsg(
	ctx context.Context,
	message *natsgo.Msg,
	_ ...jetstream.PublishOpt,
) (*jetstream.PubAck, error) {
	publisher.mutex.Lock()
	publisher.attempts++
	publisher.records = append(publisher.records, recordedDeviceFactMessage{
		subject:        message.Subject,
		messageID:      message.Header.Get(natsgo.MsgIdHdr),
		expectedStream: message.Header.Get(natsgo.ExpectedStreamHdr),
		traceparent:    message.Header.Get(traceparentHeaderKey),
		tracestate:     message.Header.Get(tracestateHeaderKey),
		payload:        append([]byte(nil), message.Data...),
	})
	shouldFail := publisher.failAll || publisher.failures > 0
	if publisher.failures > 0 {
		publisher.failures--
	}
	block := publisher.block
	shouldBlock := publisher.blocked
	duplicate := publisher.duplicate
	stream := publisher.ackStream
	publisher.mutex.Unlock()
	publisher.change.signal()

	if shouldBlock {
		if block == nil {
			<-ctx.Done()
			return nil, ctx.Err()
		}
		select {
		case <-block:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	if shouldFail {
		return nil, errors.New("device fact broker unavailable")
	}
	if stream == "" {
		stream = DeviceFactStreamName
	}
	return &jetstream.PubAck{Stream: stream, Duplicate: duplicate}, nil
}

func (publisher *recordingDeviceFactPublisher) failNext(count int) {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	publisher.failures = count
}

func (publisher *recordingDeviceFactPublisher) persistFailure(failing bool) {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	publisher.failAll = failing
}

func (publisher *recordingDeviceFactPublisher) reportDuplicates() {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	publisher.duplicate = true
}

func (publisher *recordingDeviceFactPublisher) acknowledgeInStream(name string) {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	publisher.ackStream = name
}

// holdAllPublications makes every publication wait on release until it is closed
// or its context ends. A nil release holds each publication until its context
// ends.
func (publisher *recordingDeviceFactPublisher) holdAllPublications(release chan struct{}) {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	publisher.block = release
	publisher.blocked = true
}

func (publisher *recordingDeviceFactPublisher) attemptCount() int {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	return publisher.attempts
}

func (publisher *recordingDeviceFactPublisher) recorded() []recordedDeviceFactMessage {
	publisher.mutex.Lock()
	defer publisher.mutex.Unlock()
	return append([]recordedDeviceFactMessage(nil), publisher.records...)
}

// observingDeviceFactOutbox decorates a real durable outbox so a test can wait
// for the relay to reach a durable state instead of polling the database.
type observingDeviceFactOutbox struct {
	devices.DeviceFactOutbox

	change *deviceFactChange
}

func (outbox *observingDeviceFactOutbox) ListPendingDeviceFacts(
	ctx context.Context,
	limit int,
) ([]devices.PendingDeviceFact, error) {
	facts, err := outbox.DeviceFactOutbox.ListPendingDeviceFacts(ctx, limit)
	outbox.change.signal()
	return facts, err
}

func (outbox *observingDeviceFactOutbox) DeleteDeviceFact(
	ctx context.Context,
	factID devices.DeviceFactID,
) error {
	err := outbox.DeviceFactOutbox.DeleteDeviceFact(ctx, factID)
	outbox.change.signal()
	return err
}

func testDeviceFactValidator(t *testing.T) *contractsv1.Validator {
	t.Helper()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return validator
}

// discardLogger returns a logger that drops every record, for tests that observe
// relay state instead of diagnostics.
func discardLogger() *slog.Logger {
	return slog.New(slog.DiscardHandler)
}

func testDeviceFactRelayOptions() outbox.Timing {
	return outbox.Timing{
		BatchSize:        64,
		PollInterval:     time.Hour,
		RetryBackoff:     10 * time.Millisecond,
		OperationTimeout: 2 * time.Second,
	}
}

// startTestDeviceFactRelay starts one relay with production mapping and the
// injected publisher and timing, and always drains it before the test ends.
func startTestDeviceFactRelay(
	t *testing.T,
	outbox devices.DeviceFactOutbox,
	publisher outbox.Publisher,
	options outbox.Timing,
) *DeviceFactRelay {
	t.Helper()
	relay, err := startDeviceFactRelay(
		outbox, testDeviceFactValidator(t), discardLogger(), publisher, options,
	)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		drainContext, cancelDrain := context.WithTimeout(context.Background(), testFactLiveness)
		defer cancelDrain()
		_ = relay.Drain(drainContext)
	})
	return relay
}

func mustDeviceFactID(t *testing.T) devices.DeviceFactID {
	t.Helper()
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	return factID
}

func mustEntityID(t *testing.T) devices.EntityID {
	t.Helper()
	entityID, err := devices.NewEntityID()
	if err != nil {
		t.Fatal(err)
	}
	return entityID
}

func mustObservationID(t *testing.T) devices.ObservationID {
	t.Helper()
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	return observationID
}

func mustEntityEventID(t *testing.T) devices.EntityEventID {
	t.Helper()
	eventID, err := devices.NewEntityEventID()
	if err != nil {
		t.Fatal(err)
	}
	return eventID
}

func mustCorrelationID(t *testing.T) devices.CorrelationID {
	t.Helper()
	correlationID, err := devices.NewCorrelationID()
	if err != nil {
		t.Fatal(err)
	}
	return correlationID
}

// testObservationFact builds one canonical pending Observation fact with stable
// committed timestamps and a carry-over trace context, so a test can assert the
// exact wire bytes the relay must reproduce on every retry.
func testObservationFact(
	t *testing.T,
	entityID devices.EntityID,
	observedAt time.Time,
	value string,
	disposition devices.ObservationDisposition,
) devices.ObservationFact {
	t.Helper()
	sourceUpdatedAt := observedAt.Add(-3 * time.Second)
	return devices.ObservationFact{
		ID:                mustDeviceFactID(t),
		ObservationID:     mustObservationID(t),
		EntityID:          entityID,
		Disposition:       disposition,
		Value:             devices.Value(value),
		PreviousValue:     devices.Value(`null`),
		CorrelationID:     mustCorrelationID(t),
		AdapterReceivedAt: observedAt.Add(-2 * time.Second),
		SourceUpdatedAt:   &sourceUpdatedAt,
		ObservedAt:        observedAt,
		CreatedAt:         observedAt.Add(2 * time.Second),
		Trace: devices.DeviceFactTraceContext{
			Traceparent: testFactTraceparent,
			Tracestate:  testFactTracestate,
		},
	}
}

// testAvailabilityFact builds one canonical pending availability fact.
func testAvailabilityFact(
	t *testing.T,
	entityID devices.EntityID,
	status devices.EntityAvailabilityStatus,
	observedAt time.Time,
) devices.AvailabilityFact {
	t.Helper()
	return devices.AvailabilityFact{
		ID:             mustDeviceFactID(t),
		EntityID:       entityID,
		Status:         status,
		PreviousStatus: devices.EntityAvailabilityAvailable,
		Source:         "adapter_health",
		ReasonCode:     "adapter.simulator.offline",
		ReceiveOrder:   42,
		ObservedAt:     observedAt,
		CorrelationID:  mustCorrelationID(t),
		CreatedAt:      observedAt,
	}
}

// testEntityEventFact builds one canonical pending Entity Event fact.
func testEntityEventFact(
	t *testing.T,
	entityID devices.EntityID,
	name devices.EntityEventName,
	reportedAt time.Time,
) devices.EntityEventFact {
	t.Helper()
	return devices.EntityEventFact{
		ID:            mustDeviceFactID(t),
		EventID:       mustEntityEventID(t),
		EntityID:      entityID,
		Name:          name,
		CorrelationID: mustCorrelationID(t),
		ReportedAt:    reportedAt,
		ReceivedAt:    reportedAt.Add(time.Second),
		RecordedAt:    reportedAt.Add(2 * time.Second),
		CreatedAt:     reportedAt.Add(2 * time.Second),
		Trace: devices.DeviceFactTraceContext{
			Traceparent: testFactTraceparent,
			Tracestate:  testFactTracestate,
		},
	}
}

func pendingFact(sequence int64, fact devices.DeviceFact) devices.PendingDeviceFact {
	return devices.PendingDeviceFact{Sequence: sequence, Fact: fact}
}

// pendingFactID reads the stable identity of one typed pending fact. Production
// mapping reads the same field from the concrete family.
func pendingFactID(fact devices.DeviceFact) devices.DeviceFactID {
	switch typed := fact.(type) {
	case devices.ObservationFact:
		return typed.ID
	case devices.EntityEventFact:
		return typed.ID
	case devices.AvailabilityFact:
		return typed.ID
	}
	return ""
}

// decodeTestFactEnvelope validates one published payload against its family
// schema and returns the strict envelope with the family data left raw, so an
// assertion proves both the envelope and the family payload are schema-valid.
func decodeTestFactEnvelope(
	t *testing.T,
	validator *contractsv1.Validator,
	schemaID string,
	payload []byte,
) natswire.Envelope[json.RawMessage] {
	t.Helper()
	envelope, err := natswire.Decode[json.RawMessage](validator, schemaID, payload)
	if err != nil {
		t.Fatalf("decode device fact envelope: %v", err)
	}
	return envelope
}
