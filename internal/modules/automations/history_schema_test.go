package automations_test

import (
	"bytes"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

// The public contract must reject contradictory variants while accepting selected
// JSON null and exact numeric values. These are wire fixtures, not domain encodings.
func TestHistorySchemaEvidenceVariants(t *testing.T) {
	t.Parallel()
	compiler := historySchemaCompiler(t)
	for _, test := range []struct {
		name, definition, value string
		valid                   bool
	}{
		{"known null", "conditionNode", `{"id":"state","kind":"entity_state","result":"true","observation_id":"obs_1","observed_at":"2026-10-04T10:00:00Z","selected_value":null}`, true},
		{"known missing selection", "conditionNode", `{"id":"state","kind":"entity_state","result":"true","observation_id":"obs_1","observed_at":"2026-10-04T10:00:00Z"}`, false},
		{"missing entity", "conditionNode", `{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}`, true},
		{"missing entity with selection", "conditionNode", `{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing","selected_value":null}`, false},
		{"trigger match", "conditionNode", `{"id":"match","kind":"trigger","result":"true","matched_trigger_ids":["button"]}`, true},
		{"empty true intersection", "conditionNode", `{"id":"match","kind":"trigger","result":"true","matched_trigger_ids":[]}`, false},
		{"not configured", "conditionDecision", `{"mode":"not_configured","bypass_requested":false}`, true},
		{"contradictory bypass", "conditionDecision", `{"mode":"not_configured","bypass_requested":true}`, false},
		{"manual cause", "cause", `{"kind":"manual"}`, true},
		{"availability cause", "cause", `{"kind":"held_availability","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","status":"unavailable","reason_code":"adapter.unreachable"}}`, true},
		{"availability bad status", "cause", `{"kind":"held_availability","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","status":"offline","reason_code":""}}`, false},
		{"baseline cause", "cause", `{"kind":"held_baseline","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","value":15,"threshold":12,"baseline":{"hour_start":"2026-10-04T10:00:00Z","center":10,"spread":1,"samples":20,"from":"2026-09-04T10:00:00Z"}}}`, true},
		{"baseline zero spread", "cause", `{"kind":"held_baseline","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","value":15,"threshold":12,"baseline":{"hour_start":"2026-10-04T10:00:00Z","center":10,"spread":0,"samples":20,"from":"2026-09-04T10:00:00Z"}}}`, false},
		{"baseline nine samples", "cause", `{"kind":"held_baseline","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","value":15,"threshold":12,"baseline":{"hour_start":"2026-10-04T10:00:00Z","center":10,"spread":1,"samples":9,"from":"2026-09-04T10:00:00Z"}}}`, false},
		{"baseline without Baseline", "cause", `{"kind":"held_baseline","evidence":{"trigger_id":"held","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:01:00Z","value":15,"threshold":12}}`, false},
		{"manual with fact", "cause", `{"kind":"manual","fact":{}}`, false},
		{"observation null predecessor", "cause", `{"kind":"device_fact","fact":{"family":"observation","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","observation_id":"obs_1","disposition":"applied","value":9007199254740993,"previous_value":null}}`, true},
		{"event with observation value", "cause", `{"kind":"device_fact","fact":{"family":"entity_event","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","event_id":"evt_1","name":"pressed","value":null}}`, false},
		{"if read error", "branchDecision", `{"position":0,"step_id":"if","kind":"if","evaluated_at":"2026-10-04T10:00:00Z","outcome":"error","failure_code":"branch_state_read_failed","evaluations":[]}`, true},
		{"unknown failure mislabeled error", "branchDecision", `{"position":0,"step_id":"if","kind":"if","evaluated_at":"2026-10-04T10:00:00Z","outcome":"error","failure_code":"branch_condition_unknown","evaluations":[]}`, false},
		{"if then with false root", "branchDecision", `{"position":0,"step_id":"if","kind":"if","evaluated_at":"2026-10-04T10:00:00Z","outcome":"then","evaluations":[{"evaluation":{"evaluated_at":"2026-10-04T10:00:00Z","result":"false","nodes":[{"id":"match","kind":"trigger","result":"false","matched_trigger_ids":[]}]}}]}`, false},
		{"admission with Trigger evidence", "admissionEvaluation", `{"evaluated_at":"2026-10-04T10:00:00Z","result":"false","nodes":[{"id":"match","kind":"trigger","result":"false","matched_trigger_ids":[]}]}`, false},
		{"invalid Event name", "fact", `{"family":"entity_event","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","event_id":"evt_1","name":"Pressed.With Spaces"}`, false},
		{"if selected branch", "branchDecision", `{"position":0,"step_id":"if","kind":"if","evaluated_at":"2026-10-04T10:00:00Z","outcome":"branch","selected_branch_id":"other","evaluations":[]}`, false},
		{"running delay", "execution", `{"step_id":"wait","sequence":0,"kind":"delay","phase":"running","started_at":"2026-10-04T10:00:00Z","evidence":{}}`, true},
		{"completed delay after clock rollback", "execution", `{"step_id":"wait","sequence":0,"kind":"delay","phase":"succeeded","started_at":"2026-10-04T10:00:00Z","completed_at":"2026-10-03T10:00:00Z","evidence":{}}`, true},
		{"running delay with completion", "execution", `{"step_id":"wait","sequence":0,"kind":"delay","phase":"running","started_at":"2026-10-04T10:00:00Z","completed_at":"2026-10-04T10:00:00Z","evidence":{}}`, false},
		{"interrupted delay without reason", "execution", `{"step_id":"wait","sequence":0,"kind":"delay","phase":"interrupted","started_at":"2026-10-04T10:00:00Z","completed_at":"2026-10-04T10:00:00Z","evidence":{}}`, false},
		{"interrupted delay with unrelated reason", "execution", `{"step_id":"wait","sequence":0,"kind":"delay","phase":"interrupted","started_at":"2026-10-04T10:00:00Z","completed_at":"2026-10-04T10:00:00Z","evidence":{"reason_code":"command_failed"}}`, false},
	} {
		schema, compileErr := compiler.Compile("urn:hearth:schema:automation-history:v1#/$defs/" + test.definition)
		if compileErr != nil {
			t.Fatal(compileErr)
		}
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			value, err := jsonschema.UnmarshalJSON(bytes.NewBufferString(test.value))
			if err != nil {
				t.Fatal(err)
			}
			if err = schema.Validate(value); (err == nil) != test.valid {
				t.Fatalf("valid = %v, want %v: %v", err == nil, test.valid, err)
			}
		})
	}
}

func historySchemaCompiler(t *testing.T) *jsonschema.Compiler {
	t.Helper()
	compiler := jsonschema.NewCompiler()
	for uri, raw := range map[string][]byte{
		"urn:hearth:schema:automation-definition:v1": automations.AutomationDefinitionSchema(),
		"urn:hearth:schema:automation-history:v1":    automations.AutomationHistorySchema(),
	} {
		document, decodeErr := jsonschema.UnmarshalJSON(bytes.NewReader(raw))
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		if err := compiler.AddResource(uri, document); err != nil {
			t.Fatal(err)
		}
	}
	return compiler
}
