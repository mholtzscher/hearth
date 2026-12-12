package zwavejs //nolint:testpackage // Command tests exercise the private coordinator and connection seam.

import (
	"context"
	"encoding/json"
	"errors"
	"slices"
	"sync/atomic"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest"
)

// startCommandRuntime reconciles a node for Command tests.
func startCommandRuntime(
	t *testing.T,
	node nodeState,
) (*runtimeRecorder, *runtimeSession, *fakeConnection, *Adapter) {
	t.Helper()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, node),
	)
	zwave, _ := reconciledRuntime(t, session, connection)
	waitForRoutesActivated(t, session)
	return recorder, session, connection, zwave
}

// runCommand waits for the Command handler's result.
func runCommand(
	t *testing.T,
	zwave *Adapter,
	command adapter.Command,
	responder adapter.Responder,
) error {
	t.Helper()
	result := submitCommand(t, zwave, command, responder)
	select {
	case err := <-result:
		return err
	case <-time.After(harnessTimeout):
		t.Fatal("Command did not respond")
		return nil
	}
}

// enqueueCommand admits a Command synchronously, ensuring a follower is queued before a test produces the first
// Command's failure.
func enqueueCommand(
	t *testing.T,
	zwave *Adapter,
	command adapter.Command,
	responder adapter.Responder,
) chan error {
	t.Helper()
	result := make(chan error, 1)
	event := commandSubmitted{
		ctx:       t.Context(),
		command:   command,
		responder: responder,
		result:    result,
	}
	select {
	case zwave.runtimeEvents <- event:
	case <-t.Context().Done():
		t.Fatal("the runtime event channel is closed")
	}
	return result
}

// plannedCommandCase describes an expected Command translation.
type plannedCommandCase struct {
	name                 string
	node                 nodeState
	entityKey            string
	parameters           string
	wantAction           int
	wantValue            string
	wantCurrent          int
	polledValue          string
	wantObserved         string
	snapshotObservations int
}

func TestCommandPublishesExactPlannedSetValue(t *testing.T) {
	t.Parallel()
	cases := []plannedCommandCase{
		{
			name:         "binary power on",
			node:         switchNodeFixture(testNodeID, "Kitchen Switch"),
			entityKey:    "power",
			parameters:   `{"value":true}`,
			wantAction:   commandClassBinarySwitch,
			wantValue:    "true",
			wantCurrent:  commandClassBinarySwitch,
			polledValue:  "true",
			wantObserved: "true",
			// Binary Switch power publishes a snapshot Observation.
			snapshotObservations: 1,
		},
		{
			name:                 "binary power off",
			node:                 switchNodeFixture(testNodeID, "Kitchen Switch"),
			entityKey:            "power",
			parameters:           `{"value":false}`,
			wantAction:           commandClassBinarySwitch,
			wantValue:            "false",
			wantCurrent:          commandClassBinarySwitch,
			polledValue:          "false",
			wantObserved:         "false",
			snapshotObservations: 1,
		},
		{
			name:                 "multilevel brightness",
			node:                 dimmerNodeFixture(testNodeID, "Hallway Dimmer"),
			entityKey:            "brightness",
			parameters:           `{"value":40}`,
			wantAction:           commandClassMultilevelSwitch,
			wantValue:            "40",
			wantCurrent:          commandClassMultilevelSwitch,
			polledValue:          "40",
			wantObserved:         "40",
			snapshotObservations: 2,
		},
		{
			name:                 "brightness midpoint preserves actual observation",
			node:                 dimmerNodeFixture(testNodeID, "Hallway Dimmer"),
			entityKey:            "brightness",
			parameters:           `{"value":50}`,
			wantAction:           commandClassMultilevelSwitch,
			wantValue:            "50",
			wantCurrent:          commandClassMultilevelSwitch,
			polledValue:          "50",
			wantObserved:         "51",
			snapshotObservations: 2,
		},
		{
			name:                 "multilevel power on",
			node:                 dimmerNodeFixture(testNodeID, "Hallway Dimmer"),
			entityKey:            "power",
			parameters:           `{"value":true}`,
			wantAction:           commandClassMultilevelSwitch,
			wantValue:            "255",
			wantCurrent:          commandClassMultilevelSwitch,
			polledValue:          "15",
			wantObserved:         "true",
			snapshotObservations: 2,
		},
		{
			name:                 "multilevel power off",
			node:                 dimmerNodeFixture(testNodeID, "Hallway Dimmer"),
			entityKey:            "power",
			parameters:           `{"value":false}`,
			wantAction:           commandClassMultilevelSwitch,
			wantValue:            "0",
			wantCurrent:          commandClassMultilevelSwitch,
			polledValue:          "0",
			wantObserved:         "false",
			snapshotObservations: 2,
		},
	}

	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			recorder, session, connection, zwave := startCommandRuntime(t, testCase.node)
			// Matching poll evidence ends the attempt, so exact counts do not depend on observing it before a follow-up poll.
			connection.pollValueHook = func(context.Context, int, valueID) (json.RawMessage, time.Time, error) {
				return json.RawMessage(testCase.polledValue), time.Now().UTC(), nil
			}
			entityID := routeEntityID(testNodeID, testCase.entityKey)
			responder := newFakeResponder(recorder, session)

			if err := runCommand(
				t,
				zwave,
				commandFixture(entityID, testCase.parameters, time.Now().Add(time.Minute)),
				responder,
			); err != nil {
				t.Fatalf("Command error: %v", err)
			}
			waitFor(t, "linked poll evidence", func() bool {
				return len(connection.recordedPollCalls()) == 1 &&
					len(responder.Observations()) == 1
			})
			assertPlannedWrite(t, connection, testCase)
			assertPlannedPoll(t, connection, testCase.wantCurrent)
			responder.RequireResponse(t, adaptertest.Accepted)
			requireCommandEvidence(t, responder.Observations(), entityID, testCase.wantObserved)
			// The Command Entity is linked. The Multilevel Switch poll publishes its sibling's State as an ordinary
			// Observation.
			wantOrdinary := testCase.snapshotObservations
			if testCase.snapshotObservations == 2 {
				wantOrdinary++
			}
			if got := len(session.recordedObservations()); got != wantOrdinary {
				t.Fatalf("ordinary Observations = %d, want %d including poll siblings",
					got, wantOrdinary)
			}
		})
	}
}

func requireCommandEvidence(t *testing.T, observations []adapter.Observation, entityID string, values ...string) {
	t.Helper()
	if len(observations) != len(values) {
		t.Fatalf("Command evidence for %s = %v, want %v", entityID, linkedValues(observations), values)
	}
	for index, observation := range observations {
		assertPlannedLinkedObservation(t, observation, entityID, values[index])
	}
}

func assertPlannedLinkedObservation(t *testing.T, linked adapter.Observation, entityID, wantObserved string) {
	t.Helper()
	if linked.EntityID != entityID {
		t.Fatalf("linked Entity = %s, want %s", linked.EntityID, entityID)
	}
	if string(linked.Value) != wantObserved {
		t.Fatalf("linked State = %s, want actual normalized State %s", linked.Value, wantObserved)
	}
}

// assertPlannedWrite checks the upstream node, Value ID, and value.
func assertPlannedWrite(t *testing.T, connection *fakeConnection, testCase plannedCommandCase) {
	t.Helper()
	writes := connection.recordedSetCalls()
	if len(writes) != 1 {
		t.Fatalf("writes = %d, want 1", len(writes))
	}
	write := writes[0]
	if write.NodeID != testNodeID {
		t.Fatalf("write node = %d, want %d", write.NodeID, testNodeID)
	}
	if write.ValueID.CommandClass != testCase.wantAction ||
		write.ValueID.Endpoint != 0 || write.ValueID.Property.Name != valuePropertyTargetValue {
		t.Fatalf("write Value ID = %+v, want cc %d endpoint 0 targetValue",
			write.ValueID, testCase.wantAction)
	}
	if write.Value != testCase.wantValue {
		t.Fatalf("write value = %s, want %s", write.Value, testCase.wantValue)
	}
}

// assertPlannedPoll checks the correlated poll of the planned current Value ID.
func assertPlannedPoll(t *testing.T, connection *fakeConnection, wantCommandClass int) {
	t.Helper()
	polls := connection.recordedPollCalls()
	if len(polls) != 1 {
		t.Fatalf("polls = %d, want 1", len(polls))
	}
	if polls[0].CommandClass != wantCommandClass || polls[0].Property.Name != valuePropertyCurrentValue {
		t.Fatalf("poll Value ID = %+v, want cc %d currentValue", polls[0], wantCommandClass)
	}
}

// The client owns wire status decoding. Exercise the coordinator with the results SetValue returns.
func TestCommandSetValueResults(t *testing.T) {
	t.Parallel()
	malformed := &malformedResultError{Command: commandSetValue}
	cases := []struct {
		name         string
		status       setValueStatus
		clientErr    error
		wantResponse adaptertest.ResponseKind
		wantErr      error
		wantPolls    int
		wantLinked   int
	}{
		{"success", setValueStatusSuccess, nil, adaptertest.Accepted, nil, 1, 1},
		{"working", setValueStatusWorking, nil, adaptertest.Accepted, nil, 1, 1},
		{"success unsupervised", setValueStatusSuccessUnsupervised, nil, adaptertest.Accepted, nil, 1, 1},
		{
			"invalid value", setValueStatusUnrecognized,
			&setValueRefusedError{Status: setValueStatusInvalidValue},
			adaptertest.Rejected, nil, 0, 0,
		},
		{
			"no device support", setValueStatusUnrecognized,
			&setValueRefusedError{Status: setValueStatusNoDeviceSupport},
			adaptertest.Rejected, nil, 0, 0,
		},
		{
			"unrecognized status", setValueStatusUnrecognized, malformed,
			adaptertest.Unavailable, malformed, 0, 0,
		},
	}
	for _, testCase := range cases {
		t.Run(testCase.name, func(t *testing.T) {
			t.Parallel()
			synctest.Test(t, func(t *testing.T) {
				recorder, session, connection, zwave := startCommandRuntime(t, switchNodeFixture(testNodeID, "Switch"))
				connection.setValueHook = func(context.Context, int, valueID, json.RawMessage) (setValueStatus, error) {
					return testCase.status, testCase.clientErr
				}
				responder := newFakeResponder(recorder, session)
				entityID := routeEntityID(testNodeID, "power")
				command := commandFixture(entityID, `{"value":true}`, time.Now().Add(time.Minute))
				err := runCommand(t, zwave, command, responder)
				synctest.Wait()
				responder.RequireResponse(t, testCase.wantResponse)
				if !errors.Is(err, testCase.wantErr) {
					t.Fatalf("Command error = %v, want %v", err, testCase.wantErr)
				}
				if got := len(connection.recordedSetCalls()); got != 1 {
					t.Fatalf("writes = %d, want 1", got)
				}
				if got := len(connection.recordedPollCalls()); got != testCase.wantPolls {
					t.Fatalf("polls = %d, want %d", got, testCase.wantPolls)
				}
				if got := len(responder.Observations()); got != testCase.wantLinked {
					t.Fatalf("linked Observations = %d, want %d", got, testCase.wantLinked)
				}
			})
		})
	}
}

func TestCommandPollMismatchFollowUpsAndEventsAreNeverLinked(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
	)
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	zwave.pollHintInterval = 300 * time.Millisecond
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)
	entityID := routeEntityID(testNodeID, "brightness")
	responder := newFakeResponder(recorder, session)
	current := testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue)

	if err := runCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":40}`, time.Now().Add(time.Minute)),
		responder,
	); err != nil {
		t.Fatalf("Command error: %v", err)
	}
	waitFor(t, "first linked poll", func() bool {
		return len(session.recordedLinked()) == 1 && len(session.recordedObservations()) == 3
	})

	// The Event remains ordinary evidence and may accelerate the next correlated poll, but the mismatch also guarantees
	// a follow-up without another Event.
	connection.emit(valueUpdatedEvent(current, "70"))
	waitFor(t, "second linked poll", func() bool {
		return len(session.recordedLinked()) == 2 && len(session.recordedObservations()) == 6
	})

	connection.setPolledNodeState(dimmerNodeAtLevel(23, "40"))
	connection.emit(valueUpdatedEvent(current, "40"))
	waitFor(t, "matching linked poll", func() bool {
		return len(session.recordedLinked()) == 3 && len(session.recordedObservations()) == 9
	})

	if got, want := linkedValues(session.recordedLinked()), []string{"15", "15", "40"}; !equalStrings(got, want) {
		t.Fatalf("linked values = %v, want %v", got, want)
	}
	for _, value := range linkedValues(session.recordedLinked()) {
		if value == "71" {
			t.Fatal("a value update Event was linked as Command evidence")
		}
	}
	if got, want := observationValues(session.recordedObservations()),
		[]string{"true", "15", "true", "true", "71", "true", "true", "40", "true"}; !equalStrings(got, want) {
		t.Fatalf("ordinary Observation values = %v, want %v", got, want)
	}
	if got := len(connection.recordedSetCalls()); got != 1 {
		t.Fatalf("writes = %d, want 1", got)
	}
	responder.RequireResponse(t, adaptertest.Accepted)

	// A matching linked Observation ends the attempt and releases its FIFO slot.
	second := newFakeResponder(recorder, session)
	if err := runCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":40}`, time.Now().Add(time.Minute)),
		second,
	); err != nil {
		t.Fatalf("second Command error: %v", err)
	}
	second.RequireResponse(t, adaptertest.Accepted)
	waitFor(t, "second Command evidence", func() bool { return len(second.Observations()) > 0 })
	requireCommandEvidence(t, responder.Observations(), entityID, "15", "15", "40")
	requireCommandEvidence(t, second.Observations(), entityID, "40")
}

func TestCommandCoalescesHintsNoFasterThanThePollInterval(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
	)
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	// A long injected interval stands in for the production 250 ms floor, so the assertion stays fast without weakening
	// the invariant.
	const interval = 80 * time.Millisecond
	zwave.pollHintInterval = interval
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	entityID := routeEntityID(testNodeID, "brightness")
	responder := newFakeResponder(recorder, session)
	if err := runCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":40}`, time.Now().Add(time.Minute)),
		responder,
	); err != nil {
		t.Fatalf("Command error: %v", err)
	}
	waitFor(t, "first linked poll", func() bool { return len(session.recordedLinked()) == 1 })

	current := testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue)
	connection.emit(valueUpdatedEvent(current, "41"))
	connection.emit(valueUpdatedEvent(current, "42"))
	connection.emit(valueUpdatedEvent(current, "43"))
	waitFor(t, "coalesced second poll", func() bool { return len(session.recordedLinked()) == 2 })

	responder.RequireResponse(t, adaptertest.Accepted)
	times := connection.recordedPollTimes()
	if len(times) != 2 {
		t.Fatalf("polls = %d, want 2 coalesced polls", len(times))
	}
	if elapsed := times[1].Sub(times[0]); elapsed < interval {
		t.Fatalf("hint polls %s apart, want at least %s", elapsed, interval)
	}
}

func TestCommandIsFIFOPerNodeAndConcurrentAcrossNodes(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeAtLevel(23, "50"), dimmerNodeFixture(24, "Porch Dimmer")),
	)
	gate := make(chan struct{})
	connection.setValueHook = func(
		ctx context.Context,
		nodeID int,
		_ valueID,
		value json.RawMessage,
	) (setValueStatus, error) {
		if nodeID == 23 {
			select {
			case <-gate:
				connection.setPolledNodeState(dimmerNodeAtLevel(nodeID, string(value)))
			case <-ctx.Done():
				return setValueStatusUnrecognized, ctx.Err()
			}
		}
		return setValueStatusSuccess, nil
	}
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	firstResponder := newFakeResponder(recorder, session)
	secondResponder := newFakeResponder(recorder, session)
	thirdResponder := newFakeResponder(recorder, session)
	first := submitCommand(t, zwave, commandFixture(
		routeEntityID(testNodeID, "brightness"), `{"value":50}`, time.Now().Add(time.Minute),
	), firstResponder)
	waitFor(t, "first write in flight", func() bool { return writeCountFor(connection, 23) == 1 })
	second := enqueueCommand(t, zwave, commandFixture(
		routeEntityID(testNodeID, "brightness"), `{"value":20}`, time.Now().Add(time.Minute),
	), secondResponder)
	third := submitCommand(t, zwave, commandFixture(
		routeEntityID(24, "brightness"), `{"value":15}`, time.Now().Add(time.Minute),
	), thirdResponder)

	// Node 24 is a different node, so it dispatches while node 23 is blocked, while the second Command of node 23 waits
	// for its node's FIFO slot.
	waitFor(t, "concurrent node dispatch", func() bool {
		return writeCountFor(connection, 24) == 1
	})
	if got := writeCountFor(connection, 23); got != 1 {
		t.Fatalf("node 23 writes while blocked = %d, want 1 (FIFO)", got)
	}
	close(gate)

	for _, result := range []chan error{first, second, third} {
		select {
		case err := <-result:
			if err != nil {
				t.Fatalf("Command error: %v", err)
			}
		case <-time.After(harnessTimeout):
			t.Fatal("Command did not respond")
		}
	}
	if got, want := writeValuesFor(connection, 23), []string{"50", "20"}; !equalStrings(got, want) {
		t.Fatalf("node 23 write values = %v, want %v", got, want)
	}
	for _, responder := range []*fakeResponder{firstResponder, secondResponder, thirdResponder} {
		responder.RequireResponse(t, adaptertest.Accepted)
	}
	waitFor(t, "all three Command polls", func() bool {
		return len(firstResponder.Observations()) > 0 && len(secondResponder.Observations()) > 0 &&
			len(thirdResponder.Observations()) > 0
	})
	// Native level 50 normalizes to 51 percent.
	requireCommandEvidence(t, firstResponder.Observations(), routeEntityID(23, "brightness"), "51")
	requireCommandEvidence(t, secondResponder.Observations(), routeEntityID(23, "brightness"), "20")
	requireCommandEvidence(t, thirdResponder.Observations(), routeEntityID(24, "brightness"), "15")
}

func TestCommandDeadlineConsumesQueueTime(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
	)
	// The first write never completes, so the second Command can only ever wait.
	connection.setValueHook = func(
		ctx context.Context,
		_ int,
		_ valueID,
		_ json.RawMessage,
	) (setValueStatus, error) {
		<-ctx.Done()
		return setValueStatusUnrecognized, ctx.Err()
	}
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	entityID := routeEntityID(testNodeID, "brightness")
	blockedResponder := newFakeResponder(recorder, session)
	expiringResponder := newFakeResponder(recorder, session)
	submitCommand(t, zwave, commandFixture(entityID, `{"value":15}`, time.Now().Add(time.Minute)), blockedResponder)
	waitFor(t, "occupied FIFO slot", func() bool { return len(connection.recordedSetCalls()) == 1 })

	expiring := submitCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":20}`, time.Now().Add(150*time.Millisecond)),
		expiringResponder,
	)
	select {
	case err := <-expiring:
		if !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("queued Command error = %v, want deadline exceeded", err)
		}
	case <-time.After(harnessTimeout):
		t.Fatal("queued Command never reached its deadline")
	}
	if got := writeCountFor(connection, 23); got != 1 {
		t.Fatalf("writes = %d, want 1 (the expired Command never dispatched)", got)
	}
	expiringResponder.requireNoResponse(t)
}

func TestCommandDisconnectRejectsUnacceptedAndSilencesAccepted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		connection := newFakeConnection(
			recorder,
			versionFixture(),
			snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
		)
		pollEntered := make(chan struct{})
		connection.pollValueHook = func(
			ctx context.Context,
			_ int,
			_ valueID,
		) (json.RawMessage, time.Time, error) {
			close(pollEntered)
			<-ctx.Done()
			return nil, time.Time{}, ctx.Err()
		}
		zwave, dialer := reconciledRuntime(t, session, connection)
		waitForRoutesActivated(t, session)

		responder := newFakeResponder(recorder, session)
		entityID := routeEntityID(testNodeID, "brightness")
		first := commandFixture(entityID, `{"value":40}`, time.Now().Add(time.Minute))
		if err := runCommand(t, zwave, first, responder); err != nil {
			t.Fatalf("accepted Command handler error = %v", err)
		}
		awaitSignal(t, pollEntered, "accepted Command to poll")
		responder.RequireResponse(t, adaptertest.Accepted)

		follower := newFakeResponder(recorder, session)
		second := commandFixture(entityID, `{"value":20}`, time.Now().Add(time.Minute))
		queued := enqueueCommand(t, zwave, second, follower)
		synctest.Wait()
		follower.requireNoResponse(t)

		connection.fail(errors.New("socket closed"))
		if err := awaitCommandHandler(t, queued); err == nil {
			t.Fatal("queued Command did not report the disconnect")
		}
		waitFor(t, "reconnect dial", func() bool { return dialer.dialCount() >= 2 })
		synctest.Wait()
		responder.RequireResponse(t, adaptertest.Accepted)
		follower.RequireResponse(t, adaptertest.Unavailable)
		requireCommandEvidence(t, responder.Observations(), entityID)
		requireCommandEvidence(t, follower.Observations(), entityID)
		if got := len(connection.recordedSetCalls()); got != 1 {
			t.Fatalf("writes = %d, want only the accepted Command", got)
		}
		if got := len(session.recordedLinked()); got != 0 {
			t.Fatalf("linked Observations = %d, want 0", got)
		}
	})
}

func TestCommandTimedOutSetValueIsAmbiguousAndNeverAccepted(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, switchNodeFixture(23, "Kitchen Switch")),
	)
	// The request reports its own timeout while Hearth's deadline is still open, which is exactly the ambiguous case:
	// the write may have reached the radio.
	release := make(chan struct{})
	connection.setValueHook = func(
		context.Context,
		int,
		valueID,
		json.RawMessage,
	) (setValueStatus, error) {
		<-release
		return setValueStatusUnrecognized, &requestTimeoutError{
			Operation: commandSetValue,
			Cause:     context.DeadlineExceeded,
		}
	}
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	responder := newFakeResponder(recorder, session)
	result := submitCommand(
		t,
		zwave,
		commandFixture(routeEntityID(testNodeID, "power"), `{"value":true}`, time.Now().Add(time.Minute)),
		responder,
	)
	waitFor(t, "write in flight", func() bool { return len(connection.recordedSetCalls()) == 1 })
	close(release)
	err := awaitCommandHandler(t, result)
	if !isRequestTimeout(err) {
		t.Fatalf("Command error = %v, want a timed-out upstream request", err)
	}
	responder.RequireResponse(t, adaptertest.Unavailable)
	if !session.logs.has("adapter.command_ambiguous") {
		t.Fatalf("logs = %v, want an ambiguous diagnosis", session.logs.events)
	}
	if got := len(session.recordedLinked()); got != 0 {
		t.Fatalf("linked Observations = %d, want 0", got)
	}
}

func TestCommandRejectedParameterRejectionNeverWrites(t *testing.T) {
	t.Parallel()
	recorder, session, connection, zwave := startCommandRuntime(t, switchNodeFixture(23, "Kitchen Switch"))
	responder := newFakeResponder(recorder, session)
	if err := runCommand(
		t,
		zwave,
		commandFixture(routeEntityID(testNodeID, "power"), `{"value":"not-a-boolean"}`, time.Now().Add(time.Minute)),
		responder,
	); err != nil {
		t.Fatalf("Command error: %v", err)
	}
	responder.RequireResponse(t, adaptertest.Rejected)
	if got := len(connection.recordedSetCalls()); got != 0 {
		t.Fatalf("writes = %d, want 0", got)
	}
}

// This test protects the topology-recycle boundary of an accepted Command and fails if a stale generation can satisfy
// it with linked poll evidence, or if recycling produces a second Hearth response.
func TestCommandTopologyRecycleInvalidatesAcceptedAttemptBeforeLinkedEvidence(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
		entityID := routeEntityID(testNodeID, "brightness")
		entered := make(chan struct{})
		release := make(chan struct{})
		// The poll is answered with the value the Command asked for, so only route invalidation can prevent linked
		// evidence.
		connection.pollValueHook = func(
			context.Context,
			int,
			valueID,
		) (json.RawMessage, time.Time, error) {
			close(entered)
			<-release
			return json.RawMessage("15"), time.Now().UTC(), nil
		}
		responder := newFakeResponder(recorder, session)
		result := submitCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, time.Now().Add(time.Minute)),
			responder,
		)
		awaitSignal(t, entered, "the accepted Command to poll")

		connection.emit(nodeEvent(eventMetadataUpdated))
		waitFor(t, "topology recycle health", func() bool {
			return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
		})
		close(release)
		synctest.Wait()

		if got := len(session.recordedLinked()); got != 0 {
			t.Fatalf("linked Observations after the stale poll settled = %d, want 0", got)
		}
		responder.RequireResponse(t, adaptertest.Accepted)
		if err := awaitCommandHandler(t, result); err != nil {
			t.Fatalf("accepted Command error = %v, want nil", err)
		}
	})
}

// This test protects an in-flight command-linked publication and fails if a route invalidation leaves it running, which
// would publish linked evidence for a route that no longer exists.
func TestCommandTopologyRecycleCancelsAnInFlightLinkedPublication(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
		entityID := routeEntityID(testNodeID, "brightness")
		// Retain the signal when publication starts before the handler returns.
		linkedEntered := make(chan struct{}, 1)
		linkedCancelled := make(chan struct{})
		session.setLinkedPublishHook(func(ctx context.Context, _ adapter.Observation) error {
			select {
			case linkedEntered <- struct{}{}:
			default:
			}
			<-ctx.Done()
			close(linkedCancelled)
			return ctx.Err()
		})
		responder := newFakeResponder(recorder, session)
		result := submitCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, time.Now().Add(time.Minute)),
			responder,
		)
		if err := awaitCommandHandler(t, result); err != nil {
			t.Fatalf("accepted Command error = %v, want nil", err)
		}
		awaitSignal(t, linkedEntered, "the linked publication to start")

		connection.emit(nodeEvent(eventMetadataUpdated))
		awaitSignal(t, linkedCancelled, "the in-flight linked publication to be cancelled")
		synctest.Wait()

		if got := len(session.recordedLinked()); got != 0 {
			t.Fatalf("linked Observations after cancellation = %d, want 0", got)
		}
		responder.RequireResponse(t, adaptertest.Accepted)
		waitFor(t, "topology recycle health", func() bool {
			return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
		})
	})
}

// This test protects the absolute deadline of a write that is already on the wire and fails if the deadline frees the
// node's FIFO slot while the write is unresolved, or if it loses the ambiguous diagnosis of the write that resolved
// only afterwards.
func TestCommandDeadlineKeepsAnUnresolvedWriteAndDiagnosesItAmbiguous(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		connection := newFakeConnection(
			recorder,
			versionFixture(),
			snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
		)
		// The upstream never answers the write before the Command deadline.
		connection.setValueHook = func(
			ctx context.Context,
			_ int,
			_ valueID,
			_ json.RawMessage,
		) (setValueStatus, error) {
			<-ctx.Done()
			return setValueStatusUnrecognized, ctx.Err()
		}
		zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
		startRuntime(t, zwave)
		waitForRoutesActivated(t, session)

		entityID := routeEntityID(testNodeID, "brightness")
		blockedResponder := newFakeResponder(recorder, session)
		blocked := submitCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, time.Now().Add(150*time.Millisecond)),
			blockedResponder,
		)
		waitFor(t, "the write to reach the wire", func() bool {
			return len(connection.recordedSetCalls()) == 1
		})
		queuedResponder := newFakeResponder(recorder, session)
		queued := enqueueCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":20}`, time.Now().Add(time.Minute)),
			queuedResponder,
		)

		// The deadline must diagnose the unresolved write as ambiguous and close the generation rather than release its
		// FIFO slot for the follower.
		waitFor(t, "the unresolved write to be diagnosed", func() bool {
			return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
		})
		if !session.logs.has("adapter.command_ambiguous") {
			t.Fatalf("logs = %v, want an ambiguous write diagnosis", session.logs.events)
		}
		if got := writeCountFor(connection, testNodeID); got != 1 {
			t.Fatalf("writes = %d, want 1 behind an unresolved write", got)
		}
		blockedResponder.requireNoResponse(t)
		queuedResponder.RequireResponse(t, adaptertest.Unavailable)
		if err := awaitCommandHandler(t, blocked); err == nil {
			t.Fatal("the unresolved write reported no error")
		}
		if err := awaitCommandHandler(t, queued); err == nil {
			t.Fatal("the queue follower reported no error")
		}
	})
}

// This test protects the late-result boundary of a write that was already on the wire when its deadline passed and
// fails if a success that arrives afterwards is accepted as Command evidence instead of being diagnosed as ambiguous.
func TestCommandLateSetValueSuccessIsNeverAccepted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		connection := newFakeConnection(
			recorder,
			versionFixture(),
			snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
		)
		release := make(chan struct{})
		// The upstream answers with a documented success, but only after the Command's absolute deadline has passed.
		connection.setValueHook = func(
			context.Context,
			int,
			valueID,
			json.RawMessage,
		) (setValueStatus, error) {
			<-release
			return setValueStatusSuccess, nil
		}
		zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
		startRuntime(t, zwave)
		waitForRoutesActivated(t, session)

		entityID := routeEntityID(testNodeID, "brightness")
		responder := newFakeResponder(recorder, session)
		result := submitCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, time.Now().Add(100*time.Millisecond)),
			responder,
		)
		waitFor(t, "the write to reach the wire", func() bool {
			return len(connection.recordedSetCalls()) == 1
		})
		// Virtual time: only a Command deadline that has already expired lets this success be late.
		time.Sleep(500 * time.Millisecond)
		close(release)

		waitFor(t, "the late write to be diagnosed", func() bool {
			return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
		})
		if !session.logs.has("adapter.command_ambiguous") {
			t.Fatalf("logs = %v, want an ambiguous write diagnosis", session.logs.events)
		}
		responder.requireNoResponse(t)
		if got := len(session.recordedLinked()); got != 0 {
			t.Fatalf("linked Observations = %d, want 0", got)
		}
		if err := awaitCommandHandler(t, result); err == nil {
			t.Fatal("the late write reported no error")
		}
	})
}

// This test protects the absolute-deadline boundary of Acceptance and fails if a successful node.set_value that the
// coordinator processes at or after the Command's deadline is accepted only because its completion event reached the
// queue before the deadline-timer event.
func TestCommandLateSuccessBeforeTheTimerEventIsStillAmbiguous(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		connection := newFakeConnection(
			recorder,
			versionFixture(),
			snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
		)
		release := make(chan struct{})
		// The upstream answers with a documented success, but only once the test has queued that completion behind a
		// blocked coordinator.
		connection.setValueHook = func(
			context.Context,
			int,
			valueID,
			json.RawMessage,
		) (setValueStatus, error) {
			<-release
			return setValueStatusSuccess, nil
		}
		zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
		startRuntime(t, zwave)
		waitForRoutesActivated(t, session)

		entityID := routeEntityID(testNodeID, "brightness")
		boundary := time.Now().Add(2 * time.Second)
		responder := newFakeResponder(recorder, session)
		late := submitCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, boundary),
			responder,
		)
		waitFor(t, "the write to reach the wire", func() bool {
			return len(connection.recordedSetCalls()) == 1
		})

		// The serial coordinator blocks inside one synchronous rejection, so the write's success completion and the
		// deadline timer both queue while it is busy. The completion is queued first, so it is the event that is
		// processed first, at a virtual time past the deadline.
		blocker := &blockingResponder{entered: make(chan struct{}, 1), release: make(chan struct{})}
		blocked := submitCommand(t, zwave, commandFixture(
			"ent-does-not-exist", `{"value":true}`, time.Now().Add(time.Minute),
		), blocker)
		select {
		case <-blocker.entered:
		case <-time.After(harnessTimeout):
			t.Fatal("the coordinator never blocked on a synchronous rejection")
		}
		if !time.Now().Before(boundary) {
			t.Fatal("the test could not block the coordinator before the deadline")
		}
		close(release)
		synctest.Wait()
		time.Sleep(time.Until(boundary))
		synctest.Wait()
		close(blocker.release)
		if err := awaitCommandHandler(t, blocked); err != nil {
			t.Fatalf("the synchronous rejection returned %v, want a plain rejection", err)
		}

		blocker.RequireResponse(t, adaptertest.Unavailable)
		if err := awaitCommandHandler(t, late); err == nil {
			t.Fatal("the late success reported no error")
		}
		waitFor(t, "the late success to be diagnosed", func() bool {
			return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
		})
		if !session.logs.has("adapter.command_ambiguous") {
			t.Fatalf("logs = %v, want an ambiguous write diagnosis", session.logs.events)
		}
		responder.requireNoResponse(t)
		if got := len(session.recordedLinked()); got != 0 {
			t.Fatalf("linked Observations = %d, want 0", got)
		}
		if got := writeCountFor(connection, testNodeID); got != 1 {
			t.Fatalf("writes = %d, want 1 (no dispatch past the unresolved write)", got)
		}
	})
}

// blockingResponder blocks the coordinator's synchronous rejection path until a test releases it, so a test can queue
// other coordinator events behind one transition deterministically.
type blockingResponder struct {
	adaptertest.Responder

	entered chan struct{}
	release chan struct{}
}

func (responder *blockingResponder) RejectUnavailable(message string) error {
	if err := responder.Responder.RejectUnavailable(message); err != nil {
		return err
	}
	select {
	case responder.entered <- struct{}{}:
	default:
	}
	select {
	case <-responder.release:
	case <-time.After(harnessTimeout):
	}
	return nil
}

// This test protects the Command-deadline poll boundary and fails if an unanswered poll keeps its goroutine and waiter
// for the connection's lifetime, or if the deadline of that poll closes a healthy generation.
func TestCommandDeadlineReleasesUnansweredPolls(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		connection := newFakeConnection(
			recorder,
			versionFixture(),
			snapshotFixture(
				testHomeID,
				dimmerNodeFixture(23, "Hallway Dimmer"),
				dimmerNodeFixture(24, "Porch Dimmer"),
				dimmerNodeFixture(25, "Side Dimmer"),
			),
		)
		var released atomic.Int64
		// The upstream never answers these polls, so only the Command deadline can release them. Each poll returns its own
		// context error, exactly as the production client does for an abandoned correlation.
		connection.pollValueHook = func(
			ctx context.Context,
			_ int,
			_ valueID,
		) (json.RawMessage, time.Time, error) {
			<-ctx.Done()
			released.Add(1)
			return nil, time.Time{}, ctx.Err()
		}
		zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
		startRuntime(t, zwave)
		waitForRoutesActivated(t, session)

		entityID := func(nodeID int) string { return routeEntityID(nodeID, "brightness") }
		deadline := time.Now().Add(150 * time.Millisecond)
		for _, nodeID := range []int{23, 24, 25} {
			responder := newFakeResponder(recorder, session)
			command := commandFixture(entityID(nodeID), `{"value":40}`, deadline)
			if err := runCommand(t, zwave, command, responder); err != nil {
				t.Fatalf("node %d Command error = %v", nodeID, err)
			}
			responder.RequireResponse(t, adaptertest.Accepted)
		}
		synctest.Wait()
		if got := len(connection.recordedPollCalls()); got != 3 {
			t.Fatalf("polls started = %d, want one per Command", got)
		}
		time.Sleep(time.Until(deadline) - time.Nanosecond)
		synctest.Wait()
		if got := released.Load(); got != 0 {
			t.Fatalf("polls released before the deadline = %d, want 0", got)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if got := released.Load(); got != 3 {
			t.Fatalf("polls released at the deadline = %d, want 3", got)
		}

		// The same generation can dispatch and poll another Command on the released node.
		responder := newFakeResponder(recorder, session)
		command := commandFixture(entityID(23), `{"value":40}`, time.Now().Add(time.Minute))
		if err := runCommand(t, zwave, command, responder); err != nil {
			t.Fatalf("Command after deadline polls = %v, want the generation still usable", err)
		}
		synctest.Wait()
		responder.RequireResponse(t, adaptertest.Accepted)
		if got := len(connection.recordedPollCalls()); got != 4 {
			t.Fatalf("polls after follow-up Command = %d, want 4", got)
		}
		assertHealthyGeneration(t, session)
	})
}

// writeCountFor counts the recorded writes of one node.
func writeCountFor(connection *fakeConnection, nodeID int) int {
	count := 0
	for _, call := range connection.recordedSetCalls() {
		if call.NodeID == nodeID {
			count++
		}
	}
	return count
}

// writeValuesFor returns the recorded upstream values of one node in order.
func writeValuesFor(connection *fakeConnection, nodeID int) []string {
	values := make([]string, 0)
	for _, call := range connection.recordedSetCalls() {
		if call.NodeID == nodeID {
			values = append(values, call.Value)
		}
	}
	return slices.Clip(values)
}

// linkedValues renders the typed State of every linked Observation in order.
func linkedValues(observations []adapter.Observation) []string {
	return observationValues(observations)
}

// setValueSuccessResult is the schema-29 double-wrapped successful status.
func setValueSuccessResult() map[string]any {
	return map[string]any{"result": map[string]any{"status": setValueStatusSuccess}}
}

// awaitSignal waits for one bounded scripted-server signal.
func awaitSignal(t *testing.T, signal <-chan struct{}, description string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(harnessTimeout):
		t.Fatalf("timed out waiting for %s", description)
	}
}

// awaitCommandHandler waits for one Command handler's single result.
func awaitCommandHandler(t *testing.T, result <-chan error) error {
	t.Helper()
	select {
	case err := <-result:
		return err
	case <-time.After(harnessTimeout):
		t.Fatal("Command did not respond")
		return nil
	}
}

// assertHealthyGeneration asserts that a generation never reported unhealthy and never reconnected.
func assertHealthyGeneration(t *testing.T, session *runtimeSession) {
	t.Helper()
	session.mutex.Lock()
	defer session.mutex.Unlock()
	for _, report := range session.health {
		if report.Status == adapter.HealthUnhealthy {
			t.Fatalf("unhealthy report = %#v, want a healthy generation", report)
		}
	}
	if session.logs.has("dependency.retrying") {
		t.Fatal("the generation reconnected")
	}
}

type failedAcceptResponder struct {
	adaptertest.Responder

	err error
}

func (responder *failedAcceptResponder) Accept() (adapter.CommandEvidence, error) {
	if _, err := responder.Responder.Accept(); err != nil {
		return nil, err
	}
	return nil, responder.err
}

// A failed acceptance response cannot prove a Working write finished. The follower must not dispatch until the first
// attempt's absolute deadline.
func TestCommandFailedAcceptHoldsNodeFIFO(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Dimmer"))
		connection.setValueHook = func(context.Context, int, valueID, json.RawMessage) (setValueStatus, error) {
			return setValueStatusWorking, nil
		}
		entityID := routeEntityID(testNodeID, "brightness")
		deadline := time.Now().Add(time.Second)
		first := commandFixture(entityID, `{"value":40}`, deadline)
		failed := &failedAcceptResponder{err: errors.New("accept response could not be published")}
		if err := runCommand(t, zwave, first, failed); !errors.Is(err, failed.err) {
			t.Fatalf("Command error = %v, want %v", err, failed.err)
		}
		follower := newFakeResponder(recorder, session)
		second := submitCommand(t, zwave,
			commandFixture(entityID, `{"value":20}`, time.Now().Add(time.Minute)), follower)
		synctest.Wait()
		time.Sleep(time.Until(deadline) - time.Nanosecond)
		synctest.Wait()
		select {
		case err := <-second:
			t.Fatalf("follower handler returned before the first deadline: %v", err)
		default:
		}
		follower.requireNoResponse(t)
		if calls := len(connection.recordedSetCalls()); calls != 1 {
			t.Fatalf("SetValue calls before deadline = %d, want 1", calls)
		}
		if got := len(connection.recordedPollCalls()); got != 0 {
			t.Fatalf("polls after failed acceptance = %d, want 0", got)
		}
		time.Sleep(time.Nanosecond)
		synctest.Wait()
		if got := writeValuesFor(connection, testNodeID); !equalStrings(got, []string{"40", "20"}) {
			t.Fatalf("writes at deadline = %v, want [40 20]", got)
		}
		if err := awaitCommandHandler(t, second); err != nil {
			t.Fatalf("follower after deadline: %v", err)
		}
		failed.RequireResponse(t, adaptertest.Accepted)
		follower.RequireResponse(t, adaptertest.Accepted)
		requireCommandEvidence(t, failed.Observations(), entityID)
		requireCommandEvidence(t, follower.Observations(), entityID, "15")
	})
}

// This test protects the transport-failure boundary of SetValue dispatch and fails if an ordinary write failure aborts
// only the in-flight attempt, which releases the node's FIFO slot and writes the queued follower through the generation
// that is about to be dropped.
func TestCommandTransportFailureNeverWritesQueuedFollower(t *testing.T) {
	t.Parallel()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	connection := newFakeConnection(
		recorder,
		versionFixture(),
		snapshotFixture(testHomeID, dimmerNodeFixture(23, "Hallway Dimmer")),
	)
	entered := make(chan struct{})
	release := make(chan struct{})
	connection.setValueHook = func(
		ctx context.Context,
		_ int,
		_ valueID,
		_ json.RawMessage,
	) (setValueStatus, error) {
		select {
		case <-entered:
		default:
			close(entered)
		}
		select {
		case <-release:
		case <-ctx.Done():
			return setValueStatusUnrecognized, ctx.Err()
		}
		return setValueStatusUnrecognized, errors.New("socket closed")
	}
	zwave := newRuntimeAdapter(t, session, &fakeDialer{connections: []*fakeConnection{connection}})
	startRuntime(t, zwave)
	waitForRoutesActivated(t, session)

	entityID := routeEntityID(testNodeID, "brightness")
	firstResponder := newFakeResponder(recorder, session)
	first := enqueueCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":15}`, time.Now().Add(time.Minute)),
		firstResponder,
	)
	awaitSignal(t, entered, "the first write to reach the wire")

	// The follower is admitted synchronously, so it occupies the node's FIFO behind the blocked first write before the
	// failure is produced.
	secondResponder := newFakeResponder(recorder, session)
	second := enqueueCommand(
		t,
		zwave,
		commandFixture(entityID, `{"value":20}`, time.Now().Add(time.Minute)),
		secondResponder,
	)
	close(release)

	waitFor(t, "the transport failure to invalidate the generation", func() bool {
		return recorder.has("health:unhealthy:" + externalSystemUnavailableReason)
	})
	if got := writeCountFor(connection, testNodeID); got != 1 {
		t.Fatalf("writes = %d, want 1 (a transport failure must not dispatch the queued follower)", got)
	}
	if err := awaitCommandHandler(t, first); err == nil {
		t.Fatal("the failed write reported no error")
	}
	if err := awaitCommandHandler(t, second); err == nil {
		t.Fatal("the queued follower reported no error")
	}
	firstResponder.RequireResponse(t, adaptertest.Unavailable)
	secondResponder.RequireResponse(t, adaptertest.Unavailable)
	if got := len(session.recordedLinked()); got != 0 {
		t.Fatalf("linked Observations = %d, want 0", got)
	}
}

// This test protects the keyed Event boundary at the runtime, and fails if a keyed value Event is projected as State or
// drives a Command poll hint by aliasing the unkeyed Value that shares its Command Class, endpoint, and property.
func TestCommandKeyedValueEventIsNotProjectedOrHinted(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
		entityID := routeEntityID(testNodeID, "brightness")
		responder := newFakeResponder(recorder, session)
		if err := runCommand(
			t,
			zwave,
			commandFixture(entityID, `{"value":15}`, time.Now().Add(time.Minute)),
			responder,
		); err != nil {
			t.Fatalf("Command error: %v", err)
		}
		waitFor(t, "the first linked poll", func() bool { return len(session.recordedLinked()) == 1 })
		responder.RequireResponse(t, adaptertest.Accepted)
		pollsBefore := len(connection.recordedPollCalls())

		current := testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue)
		connection.emit(keyedValueUpdatedEvent(current, 2, "40"))
		// Virtual time: any wrongly scheduled hint timer fires before this quiet period ends.
		time.Sleep(harnessPollHintInterval)
		synctest.Wait()

		if got := len(connection.recordedPollCalls()); got != pollsBefore {
			t.Fatalf("polls = %d, want %d (a keyed Event must not drive a hint)", got, pollsBefore)
		}
		if got := len(session.recordedObservations()); got != 3 {
			t.Fatalf("Observations = %d, want 3 including one polled sibling (a keyed Event is not State)", got)
		}
		if got := len(session.recordedLinked()); got != 1 {
			t.Fatalf("linked Observations = %d, want 1", got)
		}
	})
}

// This test protects poll-driven follow-up and fails if an accepted Command stops polling after one mismatching result
// unless another Event arrives.
func TestCommandPollMismatchSchedulesFollowUpWithoutEvent(t *testing.T) {
	t.Parallel()
	recorder, session, _, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
	zwave.pollHintInterval = 25 * time.Millisecond
	responder := newFakeResponder(recorder, session)
	command := commandFixture(
		routeEntityID(testNodeID, "brightness"), `{"value":40}`, time.Now().Add(time.Second),
	)
	if err := runCommand(t, zwave, command, responder); err != nil {
		t.Fatalf("Command error: %v", err)
	}
	responder.RequireResponse(t, adaptertest.Accepted)
	waitFor(t, "automatic follow-up poll", func() bool { return len(session.recordedLinked()) >= 2 })
}

// This test protects the poll observation fan-out and fails if a brightness poll drops the power sibling that projects
// the same Multilevel Switch Value.
func TestCommandPollPublishesSiblingObservation(t *testing.T) {
	t.Parallel()
	recorder, session, _, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
	responder := newFakeResponder(recorder, session)
	command := commandFixture(
		routeEntityID(testNodeID, "brightness"), `{"value":15}`, time.Now().Add(time.Minute),
	)
	if err := runCommand(t, zwave, command, responder); err != nil {
		t.Fatalf("Command error: %v", err)
	}
	responder.RequireResponse(t, adaptertest.Accepted)
	waitFor(t, "linked poll and sibling Observation", func() bool {
		return len(session.recordedLinked()) == 1 && len(session.recordedObservations()) == 3
	})
	got := observationValues(session.recordedObservations())
	want := []string{"true", "15", "true"}
	if !equalStrings(got, want) {
		t.Fatalf("ordinary Observation values = %v, want startup State plus polled power sibling %v", got, want)
	}
	linked := linkedValues(session.recordedLinked())
	if !equalStrings(linked, []string{"15"}) {
		t.Fatalf("linked Observation values = %v, want only the Command Entity value", linked)
	}
}

// This test protects FIFO ownership after a failed linked publication and fails if the next node Command dispatches
// before fresh linked evidence succeeds.
func TestCommandLinkedPublicationErrorKeepsNodeFIFO(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
		var linkedCalls atomic.Int32
		failedPublication := make(chan struct{})
		session.setLinkedPublishHook(func(context.Context, adapter.Observation) error {
			if linkedCalls.Add(1) == 1 {
				close(failedPublication)
				return errors.New("temporary linked publication failure")
			}
			return nil
		})
		first := newFakeResponder(recorder, session)
		firstCommand := commandFixture(
			routeEntityID(testNodeID, "brightness"), `{"value":40}`, time.Now().Add(time.Minute),
		)
		if err := runCommand(t, zwave, firstCommand, first); err != nil {
			t.Fatalf("first Command error: %v", err)
		}
		awaitSignal(t, failedPublication, "the first linked publication failure")
		follower := newFakeResponder(recorder, session)
		followerCommand := commandFixture(
			routeEntityID(testNodeID, "brightness"), `{"value":15}`, time.Now().Add(time.Minute),
		)
		followerResult := submitCommand(t, zwave, followerCommand, follower)
		// Let the follower's admission and any dispatch it wrongly triggers settle before counting writes.
		synctest.Wait()
		follower.requireNoResponse(t)
		requireCommandEvidence(t, first.Observations(), firstCommand.EntityID)
		if got := len(connection.recordedSetCalls()); got != 1 {
			t.Fatalf(
				"SetValue calls after linked publication failure = %d, want 1 while the first attempt owns FIFO",
				got,
			)
		}
		connection.setPolledNodeState(dimmerNodeAtLevel(23, "40"))
		connection.emit(
			valueUpdatedEvent(testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue), "40"),
		)
		waitFor(
			t,
			"second SetValue after linked evidence",
			func() bool { return len(connection.recordedSetCalls()) == 2 },
		)
		select {
		case err := <-followerResult:
			if err != nil {
				t.Fatalf("follower Command error: %v", err)
			}
		case <-time.After(harnessTimeout):
			t.Fatal("follower Command did not receive its acceptance")
		}
		synctest.Wait()
		first.RequireResponse(t, adaptertest.Accepted)
		follower.RequireResponse(t, adaptertest.Accepted)
		requireCommandEvidence(t, first.Observations(), firstCommand.EntityID, "40")
		requireCommandEvidence(t, follower.Observations(), followerCommand.EntityID, "40")
	})
}

// This test protects cross-path Observation order and fails if a later ordinary report reaches Session while an earlier
// linked poll publication is blocked.
func TestCommandLinkedAndOrdinaryObservationsSharePublicationOrder(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		firstNode := dimmerNodeFixture(23, "First Dimmer")
		secondNode := dimmerNodeFixture(24, "Second Dimmer")
		connection := newFakeConnection(recorder, versionFixture(), snapshotFixture(testHomeID, firstNode, secondNode))
		zwave, _ := reconciledRuntime(t, session, connection)
		waitForRoutesActivated(t, session)
		linkedEntered := make(chan struct{})
		allowLinked := make(chan struct{})
		ordinaryEntered := make(chan struct{}, 1)
		session.setLinkedPublishHook(func(ctx context.Context, _ adapter.Observation) error {
			close(linkedEntered)
			select {
			case <-allowLinked:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		secondEntityID := routeEntityID(24, "power")
		session.setPublishHook(func(_ context.Context, observation adapter.Observation) error {
			if observation.EntityID == secondEntityID {
				ordinaryEntered <- struct{}{}
			}
			return nil
		})
		responder := newFakeResponder(recorder, session)
		command := commandFixture(
			routeEntityID(testNodeID, "brightness"), `{"value":15}`, time.Now().Add(time.Minute),
		)
		if err := runCommand(t, zwave, command, responder); err != nil {
			t.Fatalf("Command error: %v", err)
		}
		responder.RequireResponse(t, adaptertest.Accepted)
		awaitSignal(t, linkedEntered, "linked publication to block")
		secondCurrent := testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue)
		connection.emit(valueUpdatedEventForNode(24, secondCurrent, "30"))
		synctest.Wait()
		select {
		case <-ordinaryEntered:
			t.Fatal("ordinary Observation overtook the blocked linked publication")
		default:
		}
		close(allowLinked)
		select {
		case <-ordinaryEntered:
		case <-time.After(harnessTimeout):
			t.Fatal("ordinary Observation did not publish after linked publication")
		}
	})
}

// This test protects linked-publication supersession and fails if a canceled older completion releases the node FIFO
// while the replacement publication is still pending.
func TestCommandSupersededLinkedCompletionDoesNotReleaseFIFO(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder, session, connection, zwave := startCommandRuntime(t, dimmerNodeFixture(23, "Hallway Dimmer"))
		firstEntered := make(chan struct{})
		firstCanceled := make(chan struct{})
		secondEntered := make(chan struct{})
		allowSecond := make(chan struct{})
		var calls atomic.Int32
		session.setLinkedPublishHook(func(ctx context.Context, _ adapter.Observation) error {
			switch calls.Add(1) {
			case 1:
				close(firstEntered)
				<-ctx.Done()
				close(firstCanceled)
				return ctx.Err()
			case 2:
				close(secondEntered)
				select {
				case <-allowSecond:
					return nil
				case <-ctx.Done():
					return ctx.Err()
				}
			default:
				return nil
			}
		})
		first := newFakeResponder(recorder, session)
		firstCommand := commandFixture(
			routeEntityID(testNodeID, "brightness"), `{"value":40}`, time.Now().Add(time.Minute),
		)
		if err := runCommand(t, zwave, firstCommand, first); err != nil {
			t.Fatalf("first Command error: %v", err)
		}
		awaitSignal(t, firstEntered, "initial linked publication")
		connection.setPolledNodeState(dimmerNodeAtLevel(23, "40"))
		current := testValueID(commandClassMultilevelSwitch, 0, valuePropertyCurrentValue)
		connection.emit(valueUpdatedEvent(current, "40"))
		awaitSignal(t, secondEntered, "replacement linked publication")
		awaitSignal(t, firstCanceled, "superseded linked publication cancellation")
		follower := newFakeResponder(recorder, session)
		followerCommand := commandFixture(
			routeEntityID(testNodeID, "brightness"), `{"value":15}`, time.Now().Add(time.Minute),
		)
		followerResult := submitCommand(t, zwave, followerCommand, follower)
		// Let the superseded completion and the follower's admission settle before counting writes.
		synctest.Wait()
		follower.requireNoResponse(t)
		requireCommandEvidence(t, first.Observations(), firstCommand.EntityID)
		if got := len(connection.recordedSetCalls()); got != 1 {
			t.Fatalf("SetValue calls before replacement publication = %d, want 1", got)
		}
		close(allowSecond)
		waitFor(t, "follower dispatch after replacement evidence", func() bool {
			return len(connection.recordedSetCalls()) == 2
		})
		select {
		case err := <-followerResult:
			if err != nil {
				t.Fatalf("follower Command error: %v", err)
			}
		case <-time.After(harnessTimeout):
			t.Fatal("follower Command did not receive its acceptance")
		}
		synctest.Wait()
		first.RequireResponse(t, adaptertest.Accepted)
		follower.RequireResponse(t, adaptertest.Accepted)
		requireCommandEvidence(t, first.Observations(), firstCommand.EntityID, "40")
		requireCommandEvidence(t, follower.Observations(), followerCommand.EntityID, "40")
	})
}

// This test protects iterative FIFO draining and fails if expired queued attempts recursively call startNext until the
// goroutine stack grows per item.
func TestCommandStartNextDrainsExpiredFIFOIteratively(t *testing.T) {
	t.Parallel()
	const queuedCount = 10000
	coordinator := &runtimeCoordinator{
		attempts:        make(map[uint64]*commandAttempt, queuedCount),
		attemptsByValue: make(map[attemptValueKey]*commandAttempt),
		queues:          make(map[int]*nodeCommandQueue),
	}
	queue := &nodeCommandQueue{}
	results := make([]chan error, 0, queuedCount)
	for id := uint64(1); id <= queuedCount; id++ {
		result := make(chan error, 1)
		attempt := &commandAttempt{
			id: id, nodeID: 23, deadline: time.Now().Add(-time.Second),
			phase: phaseQueued, handlerResult: result,
		}
		coordinator.attempts[id] = attempt
		queue.queued = append(queue.queued, attempt)
		results = append(results, result)
	}
	coordinator.queues[23] = queue
	coordinator.startNext(23)
	if len(coordinator.attempts) != 0 || len(coordinator.queues) != 0 {
		t.Fatalf(
			"expired FIFO drain left %d attempts and %d queues",
			len(coordinator.attempts), len(coordinator.queues),
		)
	}
	for index, result := range results {
		if err := <-result; !errors.Is(err, context.DeadlineExceeded) {
			t.Fatalf("queued Command %d result = %v, want deadline exceeded", index, err)
		}
	}
}
