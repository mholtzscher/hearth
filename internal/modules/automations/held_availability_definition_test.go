package automations_test

import (
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// A held_availability Trigger round-trips and rejects impossible statuses or
// durations. Normalization orders statuses canonically.
func TestHeldAvailabilityTriggerDefinitionRoundTripAndValidation(t *testing.T) {
	t.Parallel()
	entityID := devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	definition := automations.Definition{
		Name: "Air sensor offline", Enabled: true,
		Triggers: []automations.Trigger{{ID: "offline", Body: automations.HeldAvailabilityTrigger{
			EntityID: entityID,
			Statuses: []devices.EntityAvailabilityStatus{
				devices.EntityAvailabilityUnknown, devices.EntityAvailabilityUnavailable,
			},
			ForSeconds: 3600,
		}}},
		Steps: []automations.Step{{ID: "wait", Body: automations.DelayStep{DurationMS: 1}}},
	}
	raw, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := decoded.Triggers[0].Body.(automations.HeldAvailabilityTrigger)
	if !ok || body.EntityID != entityID || body.ForSeconds != 3600 ||
		len(body.Statuses) != 2 ||
		body.Statuses[0] != devices.EntityAvailabilityUnavailable ||
		body.Statuses[1] != devices.EntityAvailabilityUnknown {
		t.Fatalf("decoded held_availability Trigger = %#v", decoded.Triggers[0].Body)
	}

	for _, test := range []struct {
		name string
		body automations.HeldAvailabilityTrigger
	}{
		{"no statuses", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 60}},
		{"three statuses", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 60,
			Statuses: []devices.EntityAvailabilityStatus{
				devices.EntityAvailabilityAvailable, devices.EntityAvailabilityUnavailable,
				devices.EntityAvailabilityUnknown,
			}}},
		{"duplicate statuses", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 60,
			Statuses: []devices.EntityAvailabilityStatus{
				devices.EntityAvailabilityUnavailable, devices.EntityAvailabilityUnavailable,
			}}},
		{"unknown status", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 60,
			Statuses: []devices.EntityAvailabilityStatus{"offline"}}},
		{"zero duration", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 0,
			Statuses: []devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable}}},
		{"long duration", automations.HeldAvailabilityTrigger{EntityID: entityID, ForSeconds: 2_592_001,
			Statuses: []devices.EntityAvailabilityStatus{devices.EntityAvailabilityUnavailable}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if validateErr := automations.ValidateTrigger(
				automations.Trigger{ID: "offline", Body: test.body},
			); validateErr == nil {
				t.Fatalf("Trigger %#v accepted", test.body)
			}
		})
	}
}
