package devices //nolint:testpackage // Uses the read-only reference fixture and test catalog codecs.

import (
	"bytes"
	"encoding/json"
	"errors"
	"testing"
)

func TestValidateObservationTriggerValuePointers(t *testing.T) {
	t.Parallel()
	// A synthetic type permits scalar, object and array States under one schema.
	definition, err := DefineEntityType("test.pointer/v1",
		compileTestCodec[json.RawMessage](t, "pointer-state", `{}`),
		compileTestCodec[struct{}](t, "pointer-support", `{"type":"object"}`),
		func(struct{}) error { return nil },
		func(struct{}, json.RawMessage) error { return nil },
		func(a, b json.RawMessage) bool { return bytes.Equal(a, b) },
	)
	if err != nil {
		t.Fatal(err)
	}
	catalog, err := NewTypeCatalog([]EntityTypeDefinition{definition})
	if err != nil {
		t.Fatal(err)
	}
	const array = `["off","on"]`
	for _, test := range []struct {
		name, value string
		pointers    []string
		want        error
	}{
		{"scalar root", `21600`, []string{""}, nil},
		{"scalar API wrapper", `21600`, []string{"/state/value"}, ErrAutomationTriggerSource},
		{"object member", `{"temperature":21600}`, []string{"/temperature"}, nil},
		{"missing object member", `{"temperature":21600}`, []string{"/state/value"}, ErrAutomationTriggerSource},
		{"array member", array, []string{"/1"}, nil},
		{"noncanonical array index", array, []string{"/01"}, ErrAutomationTriggerSource},
		{"signed positive array index", array, []string{"/+1"}, ErrAutomationTriggerSource},
		{"signed negative zero array index", array, []string{"/-0"}, ErrAutomationTriggerSource},
		{"out of range", array, []string{"/2"}, ErrAutomationTriggerSource},
		{"nested escapes", `{"a/b":[{"~1":true}]}`, []string{"/a~1b/0/~01"}, nil},
		{"later pointer out of range", `{"a/b":[1]}`, []string{"/a~1b/0", "/a~1b/1"}, ErrAutomationTriggerSource},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			reads := commandReferenceReads{view: EntityWithState{
				Entity: Entity{
					ID: commandTestEntityID, TypeID: "test.pointer/v1", Enabled: true, Support: EntitySupport(`{}`),
				},
				State: &State{EntityID: commandTestEntityID, Value: Value(test.value)},
			}}
			service := NewService(Stores{Reads: reads}, nil, catalog, commandValidationDependencies())
			got := service.ValidateObservationTrigger(t.Context(), commandTestEntityID, test.pointers)
			if !errors.Is(got, test.want) {
				t.Fatalf("pointers %q on %s: got %v, want %v", test.pointers, test.value, got, test.want)
			}
		})
	}
}

func eventSourceReads() commandReferenceReads {
	return commandReferenceReads{view: EntityWithState{Entity: Entity{
		ID: commandTestEntityID, TypeID: EntityTypeEnumeventV1, Enabled: true,
		Support: EntitySupport(`{"state":{},"operations":{},"events":{"names":["single_press"]}}`),
	}}}
}

func TestValidateObservationTriggerAndConditionEntityRequireStatefulReferences(t *testing.T) {
	t.Parallel()
	catalog := firstLightCatalog(t)
	stateful := commandReferenceReads{view: newCommandRepository().view}
	disabled := stateful
	disabled.view.Entity.Enabled = false
	disabled.view.State = nil
	missing := commandReferenceReads{err: ErrEntityNotFound}
	for _, test := range []struct {
		name          string
		id            EntityID
		reads         commandReferenceReads
		wantTrigger   error
		wantCondition error
	}{
		{"stateful", commandTestEntityID, stateful, nil, nil},
		{"disabled never observed", commandTestEntityID, disabled, nil, nil},
		{"stateless", commandTestEntityID, eventSourceReads(), ErrAutomationTriggerSource, ErrAutomationConditionEntity},
		{"malformed", "ent_not-a-uuid", stateful, ErrAutomationTriggerSource, ErrAutomationConditionEntity},
		{"missing", commandTestEntityID, missing, ErrEntityNotFound, ErrEntityNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			service := NewService(Stores{Reads: test.reads}, nil, catalog, commandValidationDependencies())
			trigger := service.ValidateObservationTrigger(t.Context(), test.id, nil)
			if !errors.Is(trigger, test.wantTrigger) {
				t.Errorf("Observation Trigger error = %v, want %v", trigger, test.wantTrigger)
			}
			condition := service.ValidateConditionEntity(t.Context(), test.id)
			if !errors.Is(condition, test.wantCondition) {
				t.Errorf("Condition error = %v, want %v", condition, test.wantCondition)
			}
		})
	}
}

func TestValidateEntityEventTriggerRequiresExactSupportedName(t *testing.T) {
	t.Parallel()
	catalog := firstLightCatalog(t)
	source := eventSourceReads()
	stateful := commandReferenceReads{view: newCommandRepository().view}
	for _, test := range []struct {
		name  string
		reads commandReferenceReads
		event EntityEventName
		want  error
	}{
		{"supported", source, "single_press", nil},
		{"unsupported", source, "long_press", ErrAutomationTriggerSource},
		{"wrong case", source, "Single_Press", ErrAutomationTriggerSource},
		{"malformed", source, "Not A Slug", ErrAutomationTriggerSource},
		{"wrong kind", stateful, "single_press", ErrAutomationTriggerSource},
		{"missing", commandReferenceReads{err: ErrEntityNotFound}, "single_press", ErrEntityNotFound},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			service := NewService(Stores{Reads: test.reads}, nil, catalog, commandValidationDependencies())
			err := service.ValidateEntityEventTrigger(t.Context(), commandTestEntityID, test.event)
			if !errors.Is(err, test.want) {
				t.Fatalf("event %q error = %v, want %v", test.event, err, test.want)
			}
		})
	}
}
