// scene.go owns Central Scene (Command Class 91) event-source Entities: planning one event-only Entity per scene Value,
// decoding live value notifications, and publishing the resulting Entity Events. A scene Value is a tap, not State, so
// it has no Observation, no Command, and no route in the State route table.

package zwavejs

import (
	"bytes"
	"encoding/json"
	"errors"
	"math"
	"slices"
	"strconv"
	"strings"

	"github.com/mholtzscher/hearth/sdk/adapter"
	sdkenumeventv1 "github.com/mholtzscher/hearth/sdk/adapter/enumeventv1"
)

const (
	// commandClassCentralScene is the Z-Wave Command Class that reports remote taps.
	commandClassCentralScene = 91

	// valuePropertyScene is the only Central Scene property that carries taps. Every other property, such as
	// slowRefresh, is configuration and never plans an Entity.
	valuePropertyScene = "scene"

	// maximumSceneKeyDigits bounds a scene key so it always fits Hearth's Entity key and external ID rules.
	maximumSceneKeyDigits = 8
)

// sceneEventNames maps the known Z-Wave JS Central Scene state labels to Hearth Entity Event names. A label outside
// this table is omitted from the Entity's Event names.
var sceneEventNames = map[string]string{ //nolint:gochecknoglobals // Read-only lookup table.
	"KeyPressed":   "pressed",
	"KeyReleased":  "released",
	"KeyHeldDown":  "held",
	"KeyPressed2x": "pressed_2x",
	"KeyPressed3x": "pressed_3x",
	"KeyPressed4x": "pressed_4x",
	"KeyPressed5x": "pressed_5x",
}

// sceneSource is the Central Scene event source of one event-only plan.
type sceneSource struct {
	// Key is the scene property key, for example "001".
	Key string
	// Names maps one numeric scene value to its Entity Event name.
	Names map[int64]string
	// Support is the fixed hearth.enum_event/v1 support used to validate every published name.
	Support sdkenumeventv1.Support
}

// sceneRouteKey is the exact upstream identity of one scene Value, scoped to the reporting node.
type sceneRouteKey struct {
	NodeID   int
	Endpoint int
	Key      string
}

func (source *sceneSource) routeKey(plan entityPlan) sceneRouteKey {
	return sceneRouteKey{NodeID: plan.NodeID, Endpoint: plan.Endpoint, Key: source.Key}
}

// sceneKey decodes a scene property key. Only a JSON string of 1..8 decimal digits is a scene key; a missing, null,
// numeric, or otherwise shaped key names no scene.
func sceneKey(raw json.RawMessage) (string, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] != '"' {
		return "", false
	}
	var key string
	if err := json.Unmarshal(trimmed, &key); err != nil {
		return "", false
	}
	if key == "" || len(key) > maximumSceneKeyDigits || !isDecimalDigits(key) {
		return "", false
	}
	return key, true
}

// sceneEntityKey is the Entity key of one scene: "scene_<key>" on the root endpoint and "scene_<key>-ep<endpoint>"
// elsewhere, matching the endpoint suffix of power and brightness.
func sceneEntityKey(endpoint int, key string) string {
	base := entityKindScene.slug() + "_" + key
	if endpoint == 0 {
		return base
	}
	return base + "-ep" + strconv.Itoa(endpoint)
}

// sceneEntityExternalID extends the endpoint external ID shape with the scene key:
// "<homeID>/node/<nodeID>/ep/<endpoint>/scene/<key>".
func sceneEntityExternalID(homeID string, nodeID, endpoint int, key string) string {
	return nodeEntityExternalID(homeID, nodeID, endpoint, entityKindScene) + "/" + key
}

// sceneEntityName uses the Value label ("Scene 001") or, without a usable label, "Scene <key>". A non-root endpoint
// prefixes its endpoint label as power and brightness do.
func sceneEntityName(endpoint int, endpointLabel, key, valueLabel string) string {
	base := strings.TrimSpace(valueLabel)
	if !validDescriptorName(base) {
		base = entityKindScene.displayName() + " " + key
	}
	if endpoint == 0 {
		return base
	}
	return endpointNamePrefix(endpoint, endpointLabel, base) + " " + base
}

// sceneEventMapping decodes metadata states into a value-to-name map and the ordered unique Event names. Unknown
// labels and non-numeric keys are omitted.
func sceneEventMapping(states map[string]string) (map[int64]string, []string) {
	values := make([]int64, 0, len(states))
	byValue := make(map[int64]string, len(states))
	for state, label := range states {
		name, known := sceneEventNames[label]
		if !known {
			continue
		}
		value, err := strconv.ParseInt(state, 10, 64)
		if err != nil {
			continue
		}
		byValue[value] = name
		values = append(values, value)
	}
	slices.Sort(values)
	names := make([]string, 0, len(values))
	for _, value := range values {
		if !slices.Contains(names, byValue[value]) {
			names = append(names, byValue[value])
		}
	}
	return byValue, names
}

// sceneSupport is the fixed event-only support: Event names and nothing else.
func sceneSupport(names []string) sdkenumeventv1.Support {
	return sdkenumeventv1.Support{
		State:      sdkenumeventv1.StateSupport{},
		Operations: sdkenumeventv1.OperationSupport{},
		Events:     sdkenumeventv1.SupportEvents{Names: names},
	}
}

// planEndpointScenes plans one event-only Entity per valid scene Value of one endpoint, ordered by scene key. A scene
// Value reported twice cannot be routed unambiguously and is skipped, as are scenes without a known Event name.
func planEndpointScenes(
	home string,
	nodeID, endpoint int,
	endpointLabel string,
	values []valueState,
) ([]entityPlan, error) {
	counts := make(map[string]int)
	byKey := make(map[string]*valueState)
	for index := range values {
		key, ok := candidateSceneKey(&values[index], endpoint)
		if !ok {
			continue
		}
		counts[key]++
		byKey[key] = &values[index]
	}
	keys := make([]string, 0, len(byKey))
	for key := range byKey {
		if counts[key] == 1 {
			keys = append(keys, key)
		}
	}
	slices.SortFunc(keys, func(left, right string) int {
		if len(left) != len(right) {
			return len(left) - len(right)
		}
		return strings.Compare(left, right)
	})
	plans := make([]entityPlan, 0, len(keys))
	for _, key := range keys {
		value := byKey[key]
		if !value.Metadata.Valid {
			continue
		}
		names, eventNames := sceneEventMapping(value.Metadata.States)
		if len(eventNames) == 0 {
			continue
		}
		plan, err := newSceneEntityPlan(sceneInput{
			Home: home, NodeID: nodeID, Endpoint: endpoint, EndpointLabel: endpointLabel,
			Key: key, ValueLabel: value.Metadata.Label, Names: names, EventNames: eventNames,
		})
		if err != nil {
			return nil, err
		}
		plans = append(plans, plan)
	}
	return plans, nil
}

// candidateSceneKey reports the scene key of one Value when it is a Central Scene "scene" Value of the endpoint.
func candidateSceneKey(value *valueState, endpoint int) (string, bool) {
	if value.Endpoint != endpoint || value.Endpoint < 0 || value.CommandClass != commandClassCentralScene ||
		value.Property.Numeric || value.Property.Invalid || value.Property.Name != valuePropertyScene {
		return "", false
	}
	return sceneKey(value.PropertyKey)
}

// sceneInput is the construction input of one scene Entity plan.
type sceneInput struct {
	Home          string
	NodeID        int
	Endpoint      int
	EndpointLabel string
	Key           string
	ValueLabel    string
	Names         map[int64]string
	EventNames    []string
}

// newSceneEntityPlan builds one event-only plan through the generated enumeventv1 descriptor facade.
func newSceneEntityPlan(input sceneInput) (entityPlan, error) {
	support := sceneSupport(input.EventNames)
	descriptor, err := sdkenumeventv1.NewEntityDescriptor(adapter.EntityMetadata{
		Key:        sceneEntityKey(input.Endpoint, input.Key),
		ExternalID: sceneEntityExternalID(input.Home, input.NodeID, input.Endpoint, input.Key),
		Name:       sceneEntityName(input.Endpoint, input.EndpointLabel, input.Key, input.ValueLabel),
	}, support)
	if err != nil {
		return entityPlan{}, err
	}
	return entityPlan{
		NodeID:     input.NodeID,
		Endpoint:   input.Endpoint,
		Kind:       entityKindScene,
		Descriptor: descriptor,
		Scene:      &sceneSource{Key: input.Key, Names: input.Names, Support: support},
	}, nil
}

// validateScenePlan enforces the invariants of one event-only plan.
func validateScenePlan(plan entityPlan) error {
	switch {
	case !validEntityKey(plan.Descriptor.Key):
		return errors.New("zwavejs: scene plan has an invalid Entity key")
	case !validDescriptorName(plan.Descriptor.Name):
		return errors.New("zwavejs: scene plan has an out-of-bounds Entity name")
	case plan.Descriptor.ExternalID == "":
		return errors.New("zwavejs: scene plan has no Entity external ID")
	case plan.Descriptor.Type == "" || len(plan.Descriptor.Support) == 0:
		return errors.New("zwavejs: scene plan descriptor is incomplete")
	case plan.Scene == nil || len(plan.Scene.Names) == 0:
		return errors.New("zwavejs: scene plan has no event names")
	default:
		return nil
	}
}

// sceneEventArgs is the decoded Value ID and reported value of one Central Scene Event. Endpoint defaults to the root.
type sceneEventArgs struct {
	Endpoint int
	Key      string
	Value    json.RawMessage
}

// decodeSceneEventArgs decodes a Central Scene "scene" Value ID. A Value outside Command Class 91, a different
// property, or a missing or malformed property key is not a scene. This decoder is separate from decodeValueEventArgs
// so a keyed scene Value can never reach a State or Command route.
func decodeSceneEventArgs(raw json.RawMessage) (sceneEventArgs, bool) {
	if len(raw) == 0 {
		return sceneEventArgs{}, false
	}
	var args struct {
		CommandClass int             `json:"commandClass"`
		Endpoint     int             `json:"endpoint"`
		Property     valueProperty   `json:"property"`
		PropertyKey  json.RawMessage `json:"propertyKey"`
		Value        json.RawMessage `json:"value"`
	}
	if err := json.Unmarshal(raw, &args); err != nil {
		return sceneEventArgs{}, false
	}
	if args.CommandClass != commandClassCentralScene || args.Property.Numeric || args.Property.Invalid ||
		args.Property.Name != valuePropertyScene {
		return sceneEventArgs{}, false
	}
	key, ok := sceneKey(args.PropertyKey)
	if !ok {
		return sceneEventArgs{}, false
	}
	return sceneEventArgs{Endpoint: args.Endpoint, Key: key, Value: args.Value}, true
}

// decodeSceneValue accepts only an integral JSON number as a scene value.
func decodeSceneValue(raw json.RawMessage) (int64, bool) {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 || trimmed[0] == '"' {
		return 0, false
	}
	var number json.Number
	if err := json.Unmarshal(trimmed, &number); err != nil {
		return 0, false
	}
	parsed, err := number.Float64()
	if err != nil || math.IsInf(parsed, 0) || math.IsNaN(parsed) || parsed != math.Trunc(parsed) ||
		math.Abs(parsed) > math.MaxInt32 {
		return 0, false
	}
	return int64(parsed), true
}

// sceneEvent builds the Entity Event of one scene value. It reports false for a value outside the plan's mapping.
func (plan entityPlan) sceneEvent(entityID string, value int64) (adapter.EntityEvent, bool, error) {
	if plan.Scene == nil {
		return adapter.EntityEvent{}, false, errors.New("zwavejs: plan has no scene source")
	}
	name, known := plan.Scene.Names[value]
	if !known {
		return adapter.EntityEvent{}, false, nil
	}
	event, err := sdkenumeventv1.NewEntityEvent(sdkenumeventv1.EntityEventInput{
		EntityID: entityID, Support: plan.Scene.Support, Name: name,
	})
	if err != nil {
		return adapter.EntityEvent{}, false, err
	}
	return event, true, nil
}

// handleValueNotification publishes exactly one Entity Event for one live Central Scene value notification. A value
// the active routes do not plan, a value outside the Entity's mapping, and any malformed notification publish nothing.
func (coordinator *runtimeCoordinator) handleValueNotification(received receivedEvent) {
	args, ok := decodeSceneEventArgs(received.Event.Event.Args)
	if !ok || args.Endpoint < 0 {
		coordinator.logIgnoredEvent(received.Event)
		return
	}
	route, routed := coordinator.snapshot.ByScene[sceneRouteKey{
		NodeID: received.Event.Event.NodeID, Endpoint: args.Endpoint, Key: args.Key,
	}]
	value, decoded := decodeSceneValue(args.Value)
	if !routed || !decoded {
		coordinator.logIgnoredEvent(received.Event)
		return
	}
	event, known, err := route.Plan.sceneEvent(route.EntityID, value)
	if err != nil || !known {
		coordinator.logIgnoredEvent(received.Event)
		return
	}
	coordinator.publishEntityEvent(event)
}

// publishEntityEvent queues one Entity Event in the generation's publication FIFO, behind earlier Observations and
// Events. A publication failure ends the runtime via taskCompleted. False means the generation ended.
func (coordinator *runtimeCoordinator) publishEntityEvent(event adapter.EntityEvent) bool {
	scope := coordinator.scope
	ctx := coordinator.effectContext(scope)
	generation := coordinator.generation
	return coordinator.enqueuePublication(scope, func() runtimeEvent {
		if scope != nil && scope.ended() {
			return taskCompleted{scope: scope, generation: generation}
		}
		if _, err := coordinator.adapter.session.PublishEntityEvent(ctx, event); err != nil {
			return taskCompleted{scope: scope, generation: generation, err: &sessionOperationError{
				operation: "publish live Z-Wave Entity Event", err: err,
			}}
		}
		return taskCompleted{scope: scope, generation: generation}
	})
}
