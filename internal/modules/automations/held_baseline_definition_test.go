package automations_test

import (
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// A held_baseline Trigger survives the strict definition codec unchanged and
// rejects an impossible direction, deviation count, pointer, or duration.
func TestHeldBaselineTriggerDefinitionRoundTripAndValidation(t *testing.T) {
	t.Parallel()
	trigger := automations.Trigger{ID: "baseline", Body: automations.HeldBaselineTrigger{
		EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Pointer:  "/temperature", Direction: automations.BaselineBelow,
		Deviations: 3.5, ForSeconds: 1800,
	}}
	definition := automations.Definition{
		Name: "Cool room", Enabled: true,
		Triggers: []automations.Trigger{trigger},
		Steps:    []automations.Step{{ID: "wait", Body: automations.DelayStep{DurationMS: 1}}},
	}
	raw, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	decoded, err := automations.DecodeDefinition(raw)
	if err != nil {
		t.Fatal(err)
	}
	body, ok := decoded.Triggers[0].Body.(automations.HeldBaselineTrigger)
	if !ok || body != trigger.Body {
		t.Fatalf("decoded held_baseline Trigger = %#v", decoded.Triggers[0].Body)
	}

	for _, test := range []struct {
		name string
		body automations.HeldBaselineTrigger
	}{
		{"bad direction", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "", Direction: "sideways", Deviations: 3, ForSeconds: 60,
		}},
		{"low deviations", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 1.9, ForSeconds: 60,
		}},
		{"high deviations", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 10.1, ForSeconds: 60,
		}},
		{"zero duration", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 3, ForSeconds: 0,
		}},
		{"long duration", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "", Direction: automations.BaselineAbove,
			Deviations: 3, ForSeconds: 2_592_001,
		}},
		{"upper-case pointer", automations.HeldBaselineTrigger{
			EntityID: trigger.EntityID(), Pointer: "/Temperature", Direction: automations.BaselineAbove,
			Deviations: 3, ForSeconds: 60,
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			if validateErr := automations.ValidateTrigger(
				automations.Trigger{ID: "baseline", Body: test.body},
			); validateErr == nil {
				t.Fatalf("Trigger %#v accepted", test.body)
			}
		})
	}
}
