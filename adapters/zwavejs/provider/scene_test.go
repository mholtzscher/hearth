package zwavejs //nolint:testpackage // Scene tests exercise private planning, decoding, and the runtime coordinator.

// scene_test.go covers Central Scene event-source Entities: planning, name mapping, live value notification decoding,
// publication ordering, and the guarantee that a scene Value never becomes State.

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/synctest"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest"
	contractenumeventv1 "github.com/mholtzscher/hearth/sdk/entitytypes/enumeventv1"
)

const (
	sceneFixtureNodeID  = 12
	sceneEventNameCount = 7
)

var fullSceneStates = map[string]string{ //nolint:gochecknoglobals // Read-only test fixture.
	"0": "KeyPressed", "1": "KeyReleased", "2": "KeyHeldDown", "3": "KeyPressed2x",
	"4": "KeyPressed3x", "5": "KeyPressed4x", "6": "KeyPressed5x",
}

// loadTranscriptEvents reads the event frames of one synthetic transcript in order.
func loadTranscriptEvents(t *testing.T, name string) []serverEvent {
	t.Helper()
	payload, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read transcript %s: %v", name, err)
	}
	events := make([]serverEvent, 0)
	for line := range strings.SplitSeq(string(payload), "\n") {
		if !strings.Contains(line, "\"type\":\"event\"") {
			continue
		}
		var event serverEvent
		if err = json.Unmarshal([]byte(line), &event); err != nil {
			t.Fatalf("testdata/%s event frame: %v", name, err)
		}
		events = append(events, event)
	}
	return events
}

func sceneValueFixture(endpoint int, key, label string, states map[string]string) valueState {
	id := valueID{
		CommandClass: commandClassCentralScene,
		Endpoint:     endpoint,
		Property:     valueProperty{Name: valuePropertyScene},
		PropertyKey:  json.RawMessage("\"" + key + "\""),
	}
	value := valueState{
		valueID:  id,
		Metadata: valueMetadata{Type: metadataTypeNumber, Readable: true, Label: label, States: states, Valid: true},
		Value:    json.RawMessage("0"),
	}
	return value
}

func sceneNodePlan(t *testing.T, endpoints []endpointState, values ...valueState) networkPlan {
	t.Helper()
	node := nodeFixture(sceneFixtureNodeID, endpoints, values)
	return planNetwork(testHomeID, snapshotFixture(testHomeID, node))
}

func TestPlanSceneTranscriptRegistration(t *testing.T) {
	t.Parallel()
	version, snapshot := loadTranscriptSnapshot(t, "scene-session.jsonl")
	plan := planNetwork(*version.HomeID, snapshot)
	node := requireOnlyNode(t, plan)
	requirePlanKeys(t, node, []string{"power", "scene_001", "scene_002"})
	for _, key := range []string{"001", "002"} {
		scene := requirePlan(t, node, "scene_"+key)
		if scene.Descriptor.ExternalID != "1a2b3c4d/node/12/ep/0/scene/"+key {
			t.Fatalf("scene %s external ID = %q", key, scene.Descriptor.ExternalID)
		}
		if scene.Descriptor.Name != "Scene "+key || scene.Descriptor.Type != contractenumeventv1.TypeID {
			t.Fatalf("scene %s descriptor = %q/%q", key, scene.Descriptor.Name, scene.Descriptor.Type)
		}
		if scene.Observe != nil || scene.PrepareSet != nil {
			t.Fatalf("scene %s has a State or Command translator", key)
		}
		var support contractenumeventv1.Support
		if err := json.Unmarshal(scene.Descriptor.Support, &support); err != nil {
			t.Fatal(err)
		}
		want := []string{"pressed", "released", "held", "pressed_2x", "pressed_3x", "pressed_4x", "pressed_5x"}
		if !slices.Equal([]string(support.Events.Names), want) {
			t.Fatalf("scene %s event names = %v, want %v", key, support.Events.Names, want)
		}
		if got := scene.Scene.Names[6]; got != "pressed_5x" || len(scene.Scene.Names) != sceneEventNameCount {
			t.Fatalf("scene %s value map = %v", key, scene.Scene.Names)
		}
	}
	if node.Registration.Device.Kind != deviceKindRelay {
		t.Fatalf("Device kind = %q, want relay", node.Registration.Device.Kind)
	}
}

func TestPlanSceneEntities(t *testing.T) {
	t.Parallel()
	partial := map[string]string{"0": "KeyPressed", "1": "Vendor", "2": "KeyHeldDown", "x": "KeyReleased"}
	badMetadata := sceneValueFixture(0, "004", "", fullSceneStates)
	badMetadata.Metadata.Valid = false
	numericKey := sceneValueFixture(0, "005", "", fullSceneStates)
	numericKey.PropertyKey = json.RawMessage("5")
	noKey := sceneValueFixture(0, "006", "", fullSceneStates)
	noKey.PropertyKey = nil
	slowRefreshID := valueID{CommandClass: commandClassCentralScene, Property: valueProperty{Name: "slowRefresh"}}
	slowRefresh := valueState{
		valueID:  slowRefreshID,
		Metadata: valueMetadata{Type: metadataTypeBoolean, Valid: true, States: fullSceneStates},
	}
	plan := sceneNodePlan(t,
		[]endpointState{rootEndpointFixture(), {Index: 1, EndpointLabel: "Top"}},
		sceneValueFixture(0, "001", "", partial),
		sceneValueFixture(1, "001", "Scene 001", fullSceneStates),
		sceneValueFixture(1, "002", "Scene 002", map[string]string{"0": "Vendor"}),
		sceneValueFixture(0, "003", "Dup", fullSceneStates),
		sceneValueFixture(0, "003", "Dup", fullSceneStates),
		sceneValueFixture(0, "007", "No states", nil),
		badMetadata, numericKey, noKey, slowRefresh,
	)
	node := requireOnlyNode(t, plan)
	requirePlanKeys(t, node, []string{"scene_001", "scene_001-ep1"})
	root := requirePlan(t, node, "scene_001")
	if root.Descriptor.Name != "Scene 001" {
		t.Fatalf("root scene name = %q, want fallback", root.Descriptor.Name)
	}
	if len(root.Scene.Names) != 2 || root.Scene.Names[0] != "pressed" || root.Scene.Names[2] != "held" {
		t.Fatalf("partial value map = %v, want only known labels", root.Scene.Names)
	}
	endpoint := requirePlan(t, node, "scene_001-ep1")
	if endpoint.Descriptor.Name != "Top Scene 001" ||
		endpoint.Descriptor.ExternalID != "1a2b3c4d/node/12/ep/1/scene/001" {
		t.Fatalf("endpoint scene identity = %q / %q", endpoint.Descriptor.Name, endpoint.Descriptor.ExternalID)
	}
}

func TestSceneWithoutKnownLabelPlansNoEntity(t *testing.T) {
	t.Parallel()
	plan := sceneNodePlan(t, []endpointState{rootEndpointFixture()},
		sceneValueFixture(0, "001", "", map[string]string{"0": "Vendor"}))
	if code := requireOnlyRejection(t, plan, sceneFixtureNodeID); code != rejectionNodeNoCapability {
		t.Fatalf("rejection = %q, want %q", code, rejectionNodeNoCapability)
	}
}

func TestSceneRoutesStayOutOfStateRoutes(t *testing.T) {
	t.Parallel()
	version, snapshot := loadTranscriptSnapshot(t, "scene-session.jsonl")
	node := requireOnlyNode(t, planNetwork(*version.HomeID, snapshot))
	routes, err := bindEntityRoutes(canonicalBinding(node.Registration), node)
	if err != nil {
		t.Fatal(err)
	}
	routeTable, err := newRouteSnapshot(routes)
	if err != nil {
		t.Fatal(err)
	}
	if len(routeTable.ByScene) != 2 || len(routeTable.ByValueID) != 1 {
		t.Fatalf("scene routes %d, State routes %d, want 2 and 1", len(routeTable.ByScene), len(routeTable.ByValueID))
	}
	keyed := valueID{
		CommandClass: commandClassCentralScene,
		Property:     valueProperty{Name: valuePropertyScene},
		PropertyKey:  json.RawMessage("\"001\""),
	}
	if got := routeTable.routesForValue(sceneFixtureNodeID, keyed); len(got) != 0 {
		t.Fatalf("keyed scene Value reached State routes: %v", got)
	}
	observations, issues := translateNodeValues(routes, time.Now(), snapshot.State.Nodes[1].Values)
	if len(observations) != 1 || len(issues) != 0 {
		t.Fatalf("snapshot observations = %d issues = %d, want only power", len(observations), len(issues))
	}
	if observations[0].Key != "power" {
		t.Fatalf("snapshot Observation Entity = %q", observations[0].Key)
	}
}

func TestValueMetadataDecodesSceneFields(t *testing.T) {
	t.Parallel()
	var metadata valueMetadata
	payload := "{\"type\":\"number\",\"label\":\"Scene 001\",\"states\":{\"0\":\"KeyPressed\"}}"
	if err := json.Unmarshal([]byte(payload), &metadata); err != nil {
		t.Fatal(err)
	}
	if !metadata.Valid || metadata.Label != "Scene 001" || metadata.States["0"] != "KeyPressed" {
		t.Fatalf("metadata = %#v", metadata)
	}
	for _, bad := range []string{"{\"states\":[1]}", "{\"label\":4}", "{\"states\":{\"0\":1}}"} {
		var mistyped valueMetadata
		if err := json.Unmarshal([]byte(bad), &mistyped); err != nil {
			t.Fatalf("%s failed decoding: %v", bad, err)
		}
		if mistyped.Valid || mistyped.States != nil || mistyped.Label != "" {
			t.Fatalf("%s metadata = %#v, want invalid", bad, mistyped)
		}
	}
}

func TestValidateServerEventAcceptsNodeValueNotification(t *testing.T) {
	t.Parallel()
	event := sceneNotification(sceneFixtureNodeID, "001", "0")
	if err := validateServerEvent(&event); err != nil {
		t.Fatalf("value notification: %v", err)
	}
	event.Event.NodeID = 0
	if err := validateServerEvent(&event); err == nil {
		t.Fatal("value notification without a node ID was accepted")
	}
}

func TestDecodeSceneEventArgs(t *testing.T) {
	t.Parallel()
	cases := map[string]bool{
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":\"001\",\"value\":0}":                true,
		"{\"commandClass\":91,\"endpoint\":2,\"property\":\"scene\",\"propertyKey\":\"001\",\"value\":0}": true,
		"{\"commandClass\":91,\"property\":\"scene\",\"value\":0}":                                        false,
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":1,\"value\":0}":                      false,
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":null,\"value\":0}":                   false,
		"{\"commandClass\":91,\"property\":\"slowRefresh\",\"propertyKey\":\"001\"}":                      false,
		"{\"commandClass\":37,\"property\":\"scene\",\"propertyKey\":\"001\"}":                            false,
		"{\"commandClass\":91,\"property\":7,\"propertyKey\":\"001\"}":                                    false,
		"[]": false,
	}
	for payload, want := range cases {
		if _, ok := decodeSceneEventArgs(json.RawMessage(payload)); ok != want {
			t.Errorf("decodeSceneEventArgs(%s) = %t, want %t", payload, ok, want)
		}
	}
	for payload, want := range map[string]bool{"0": true, "6": true, "1.5": false, "\"1\"": false, "null": false, "": false} {
		if _, ok := decodeSceneValue(json.RawMessage(payload)); ok != want {
			t.Errorf("decodeSceneValue(%q) = %t, want %t", payload, ok, want)
		}
	}
}

func TestValueAddedForSceneChangesPlan(t *testing.T) {
	t.Parallel()
	for payload, want := range map[string]bool{
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":\"004\",\"newValue\":0}":  true,
		"{\"commandClass\":91,\"property\":\"slowRefresh\",\"newValue\":false}":                false,
		"{\"commandClass\":91,\"endpoint\":-1,\"property\":\"scene\",\"propertyKey\":\"004\"}": false,
		"{\"commandClass\":91,\"property\":\"scene\",\"newValue\":0}":                          false,
	} {
		if got := sceneValueAdded(json.RawMessage(payload)); got != want {
			t.Errorf("sceneValueAdded(%s) = %t, want %t", payload, got, want)
		}
	}
}

func sceneNotification(nodeID int, key, value string) serverEvent {
	return nodeNotificationEvent(nodeID, "{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":\""+key+
		"\",\"value\":"+value+"}")
}

func nodeNotificationEvent(nodeID int, args string) serverEvent {
	var event serverEvent
	event.Type = frameTypeEvent
	event.Event.Source = eventSourceNode
	event.Event.Event = eventValueNotification
	event.Event.NodeID = nodeID
	event.Event.Args = json.RawMessage(args)
	return event
}

func sceneEntityID(key string) string { return routeEntityID(sceneFixtureNodeID, key) }

func sceneEventLog(session *runtimeSession) []string {
	events := session.recordedEntityEvents()
	log := make([]string, 0, len(events))
	for _, event := range events {
		log = append(log, event.EntityID+":"+event.Name)
	}
	return log
}

func requireSceneEvents(t *testing.T, session *runtimeSession, want ...string) {
	t.Helper()
	waitFor(t, "scene Entity Events", func() bool { return len(session.recordedEntityEvents()) >= len(want) })
	if got := sceneEventLog(session); !slices.Equal(got, want) {
		t.Fatalf("Entity Events = %v, want %v", got, want)
	}
}

func sceneRuntime(t *testing.T) (*runtimeRecorder, *runtimeSession, *fakeConnection, *Adapter, *fakeDialer) {
	t.Helper()
	recorder := &runtimeRecorder{}
	session := newRuntimeSession(recorder)
	version, snapshot := loadTranscriptSnapshot(t, "scene-session.jsonl")
	_ = version
	connection := newFakeConnection(recorder, versionFixture(), snapshot)
	second := newFakeConnection(recorder, versionFixture(), snapshot)
	zwave, dialer := reconciledRuntime(t, session, connection, second)
	return recorder, session, connection, zwave, dialer
}

func TestRuntimePublishesSceneEntityEvents(t *testing.T) {
	t.Parallel()
	recorder, session, connection, zwave, _ := sceneRuntime(t)
	waitForRoutesActivated(t, session)

	// The snapshot's current scene value is not an occurrence.
	if events := session.recordedEntityEvents(); len(events) != 0 {
		t.Fatalf("snapshot published Entity Events: %v", events)
	}
	if got := session.recordedObservations(); len(got) != 1 || got[0].EntityID != sceneEntityID("power") {
		t.Fatalf("snapshot Observations = %v, want only power", got)
	}

	frames := loadTranscriptEvents(t, "scene-session.jsonl")
	for _, frame := range frames {
		if frame.Event.Event == eventValueNotification {
			connection.emit(frame)
		}
	}
	// The transcript's last three taps (unplanned scene, out-of-map value, missing key) publish nothing.
	connection.emit(sceneNotification(sceneFixtureNodeID, "001", "1"))
	connection.emit(sceneNotification(sceneFixtureNodeID, "001", "2"))
	connection.emit(sceneNotification(sceneFixtureNodeID, "001", "2"))
	requireSceneEvents(t, session,
		sceneEntityID("scene_001")+":pressed",
		sceneEntityID("scene_002")+":held",
		sceneEntityID("scene_001")+":pressed_5x",
		sceneEntityID("scene_001")+":released",
		sceneEntityID("scene_001")+":held",
		sceneEntityID("scene_001")+":held",
	)

	// A scene Entity has no Operations.
	responder := newFakeResponder(recorder, session)
	deadline := time.Now().Add(harnessTimeout)
	result := submitCommand(
		t,
		zwave,
		commandFixture(sceneEntityID("scene_001"), "{\"value\":true}", deadline),
		responder,
	)
	if err := awaitCommandHandler(t, result); err != nil {
		t.Fatalf("scene Command result: %v", err)
	}
	responder.RequireResponse(t, adaptertest.Rejected)
}

func TestRuntimeScenePublishesNothingForOtherFrames(t *testing.T) {
	t.Parallel()
	_, session, connection, _, _ := sceneRuntime(t)
	waitForRoutesActivated(t, session)

	// A keyed scene value:updated frame, a State notification, another node's tap, and a non-scene notification
	// never become Entity Events or Observations.
	updated := valueUpdatedEventForNode(sceneFixtureNodeID, valueID{
		CommandClass: commandClassCentralScene, Property: valueProperty{Name: valuePropertyScene},
	}, "0")
	updated.Event.Args = json.RawMessage(
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":\"001\",\"newValue\":0}")
	connection.emit(updated)
	connection.emit(nodeNotificationEvent(sceneFixtureNodeID,
		"{\"commandClass\":37,\"property\":\"currentValue\",\"value\":true}"))
	connection.emit(sceneNotification(sceneFixtureNodeID+1, "001", "0"))
	connection.emit(nodeNotificationEvent(sceneFixtureNodeID,
		"{\"commandClass\":91,\"property\":\"scene\",\"propertyKey\":\"001\",\"value\":\"0\"}"))
	connection.emit(sceneNotification(sceneFixtureNodeID, "001", "0"))
	requireSceneEvents(t, session, sceneEntityID("scene_001")+":pressed")
	if got := session.recordedObservations(); len(got) != 1 {
		t.Fatalf("Observations = %d, want only the snapshot power Observation", len(got))
	}
}

func TestRuntimePublishesSceneEventBufferedDuringReconciliation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		recorder := &runtimeRecorder{}
		session := newRuntimeSession(recorder)
		_, snapshot := loadTranscriptSnapshot(t, "scene-session.jsonl")
		connection := newFakeConnection(recorder, versionFixture(), snapshot)
		healthStarted := make(chan struct{})
		release := make(chan struct{})
		session.setHealthHook(func(ctx context.Context, report adapter.HealthReport) error {
			if report.Status != adapter.HealthHealthy {
				return nil
			}
			close(healthStarted)
			select {
			case <-release:
				return nil
			case <-ctx.Done():
				return ctx.Err()
			}
		})
		reconciledRuntime(t, session, connection)
		select {
		case <-healthStarted:
		case <-time.After(harnessTimeout):
			t.Fatal("reconciliation did not start")
		}
		connection.emit(sceneNotification(sceneFixtureNodeID, "002", "3"))
		synctest.Wait()
		if events := session.recordedEntityEvents(); len(events) != 0 {
			t.Fatalf("Entity Event published before activation: %v", events)
		}
		close(release)
		requireSceneEvents(t, session, sceneEntityID("scene_002")+":pressed_2x")
		assertNotBefore(t, recorder, "entity_event:", "observation:")
	})
}

func TestRuntimeValueAddedForSceneRecyclesGeneration(t *testing.T) {
	t.Parallel()
	_, session, connection, _, dialer := sceneRuntime(t)
	waitForRoutesActivated(t, session)

	other := nodeNotificationEvent(sceneFixtureNodeID, "{}")
	other.Event.Event = eventValueAdded
	other.Event.Args = json.RawMessage("{\"commandClass\":91,\"property\":\"slowRefresh\",\"newValue\":false}")
	connection.emit(other)
	connection.emit(sceneNotification(sceneFixtureNodeID, "001", "0"))
	requireSceneEvents(t, session, sceneEntityID("scene_001")+":pressed")
	if got := dialer.dialCount(); got != 1 {
		t.Fatalf("slowRefresh value added recycled the generation: dials = %d", got)
	}

	for _, frame := range loadTranscriptEvents(t, "scene-session.jsonl") {
		if frame.Event.Event == eventValueAdded {
			connection.emit(frame)
		}
	}
	waitFor(t, "second generation", func() bool { return dialer.dialCount() == 2 })
}
