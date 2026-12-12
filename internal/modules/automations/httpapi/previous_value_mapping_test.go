package httpapi //nolint:testpackage // Tests exercise the shared public mapping.

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestObservationFactMappingPreservesNullAndOmission(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name     string
		previous devices.Value
		want     string
	}{
		{name: "absent"},
		{name: "JSON null", previous: devices.Value("null"), want: "null"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			assertTransitionValueMappings(t, test.previous, test.want)
		})
	}
}

func assertTransitionValueMappings(t *testing.T, previous devices.Value, want string) {
	t.Helper()
	fact := automations.ObservationFact{
		FactID:      "fct_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		EntityID:    "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Disposition: devices.DispositionApplied, ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Value: devices.Value("9007199254740993"), PreviousValue: previous,
		EmittedAt: time.Date(2026, 9, 22, 0, 0, 0, 0, time.UTC),
	}
	definition, err := automations.DecodeDefinition(json.RawMessage(
		`{"name":"Observation","enabled":true,"triggers":[{"id":"reading","kind":"observation","entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab","dispositions":["applied"]}],"steps":[{"id":"wait","kind":"delay","duration_ms":1}]}`,
	))
	if err != nil {
		t.Fatal(err)
	}
	run := automations.NewRunSnapshot(
		automations.Record{ID: "aut_01980000-0000-7000-8000-000000000001", Revision: 1, Definition: definition},
		"arn_01980000-0000-7000-8000-000000000001",
		automations.DeviceFactCause{Fact: fact}, []automations.TriggerID{"reading"},
		automations.NotConfiguredDecision(), fact.EmittedAt,
	)
	body, err := automationRunBody(run)
	if err != nil {
		t.Fatal(err)
	}
	encoded, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	var fields map[string]json.RawMessage
	if err = json.Unmarshal(encoded, &fields); err != nil {
		t.Fatal(err)
	}
	for _, removed := range []string{"source", "fact", "held_state"} {
		if _, present := fields[removed]; present {
			t.Errorf("Run emitted removed provenance field %s", removed)
		}
	}
	var cause map[string]json.RawMessage
	if err = json.Unmarshal(fields["cause"], &cause); err != nil {
		t.Fatal(err)
	}
	if string(cause["kind"]) != `"device_fact"` {
		t.Fatalf("Run cause = %s", fields["cause"])
	}
	if err = json.Unmarshal(cause["fact"], &fields); err != nil {
		t.Fatal(err)
	}
	if string(fields["family"]) != `"observation"` ||
		string(fields["fact_id"]) != `"fct_01890f47-7a6b-7c4d-8e9f-0123456789ab"` ||
		string(fields["observation_id"]) != `"obs_01890f47-7a6b-7c4d-8e9f-0123456789ab"` {
		t.Errorf("Run Observation identity = %s", cause["fact"])
	}
	if _, present := fields["variant"]; present {
		t.Errorf("Run emitted overloaded variant")
	}
	if _, present := fields["causation_id"]; present {
		t.Errorf("Run emitted overloaded causation_id")
	}
	if got := string(fields["value"]); got != "9007199254740993" {
		t.Errorf("Run observation number = %s, want exact integer", got)
	}
	got, present := fields["previous_value"]
	if want == "" {
		if present {
			t.Errorf("Run emitted absent predecessor as %s", got)
		}
		return
	}
	if !present || string(got) != want {
		t.Errorf("Run previous_value = %s (present %v), want %s", got, present, want)
	}
}
