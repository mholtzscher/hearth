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
	const withOffset = `{"id":"now","kind":"date_time","local_time":"2026-12-22T20:00","timezone":"UTC","result":"true","offset_seconds":`
	const evening = `{"id":"evening","kind":"date_time","local_time":"2026-12-22T15:00","timezone":"America/New_York","offset_seconds":-18000,"result":"true"}`
	const firstStage = `{"started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:00:01Z","confirmed_at":"2026-10-04T10:00:01Z"}`
	const secondStage = `{"started_at":"2026-10-04T10:00:02Z","due_at":"2026-10-04T10:00:03Z","confirmed_at":"2026-10-04T10:00:03Z"}`
	const sequence = `{"kind":"sequence","evidence":{"trigger_id":"dryer","stages":[`
	const failedIf = `{"step_id":"if","sequence":0,"kind":"if","phase":"failed","started_at":"2026-10-04T10:00:00Z","completed_at":"2026-10-04T10:00:00Z","evidence":`
	const unknown = `[{"evaluation":{"evaluated_at":"2026-10-04T10:00:00Z","result":"unknown","nodes":[{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}]}}]`

	for _, test := range []struct {
		name, definition, value string
		valid                   bool
	}{
		{"date and time admission", "admissionEvaluation", `{"evaluated_at":"2026-12-22T20:00:00Z","result":"true","nodes":[` + evening + `]}`, true},
		{"unknown date and time", "conditionNode", `{"id":"now","kind":"date_time","local_time":"2026-12-22T20:00","timezone":"UTC","offset_seconds":0,"result":"unknown"}`, false},
		{"year zero", "conditionNode", `{"id":"now","kind":"date_time","local_time":"0000-12-31T20:00","timezone":"UTC","offset_seconds":0,"result":"false"}`, false},
		{"timezone with whitespace", "conditionNode", `{"id":"now","kind":"date_time","local_time":"2026-12-22T20:00","timezone":"America/New York","offset_seconds":-18000,"result":"false"}`, false},
		{"minimum offset", "conditionNode", withOffset + "-86399}", true},
		{"maximum offset", "conditionNode", withOffset + "86399}", true},
		{"below minimum offset", "conditionNode", withOffset + "-86400}", false},
		{"above maximum offset", "conditionNode", withOffset + "86400}", false},
		{"missing offset", "conditionNode", `{"id":"now","kind":"date_time","local_time":"2026-12-22T20:00","timezone":"UTC","result":"false"}`, false},
		{"known null", "conditionNode", `{"id":"state","kind":"entity_state","result":"true","observation_id":"obs_1","observed_at":"2026-10-04T10:00:00Z","selected_value":null}`, true},
		{"known missing selection", "conditionNode", `{"id":"state","kind":"entity_state","result":"true","observation_id":"obs_1","observed_at":"2026-10-04T10:00:00Z"}`, false},
		{"missing entity", "conditionNode", `{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing"}`, true},
		{"missing entity with selection", "conditionNode", `{"id":"state","kind":"entity_state","result":"unknown","unknown_reason":"entity_missing","selected_value":null}`, false},
		{"trigger match", "conditionNode", `{"id":"match","kind":"trigger","result":"true","matched_trigger_ids":["button"]}`, true},
		{"empty true intersection", "conditionNode", `{"id":"match","kind":"trigger","result":"true","matched_trigger_ids":[]}`, false},
		{"not configured", "conditionDecision", `{"mode":"not_configured","bypass_requested":false}`, true},
		{"contradictory bypass", "conditionDecision", `{"mode":"not_configured","bypass_requested":true}`, false},
		{"sequence cause", "cause", sequence + firstStage + "," + secondStage + `],"deadline":"2026-10-04T11:00:01Z"}}`, true},
		{"single stage", "cause", sequence + firstStage + `]}}`, true},
		{"empty sequence", "cause", sequence + `]}}`, false},
		{"single stage deadline", "cause", sequence + firstStage + `],"deadline":"2026-10-04T11:00:01Z"}}`, false},
		{"removed hold cause", "cause", `{"kind":"held_state","evidence":{"trigger_id":"dryer","started_at":"2026-10-04T10:00:00Z","due_at":"2026-10-04T10:00:01Z"}}`, false},
		{"null deadline", "cause", sequence + firstStage + "," + secondStage + `],"deadline":null}}`, false},
		{"manual cause", "cause", `{"kind":"manual"}`, true},
		{"manual with fact", "cause", `{"kind":"manual","fact":{}}`, false},
		{"observation null predecessor", "cause", `{"kind":"device_fact","fact":{"family":"observation","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","observation_id":"obs_1","disposition":"applied","value":9007199254740993,"previous_value":null}}`, true},
		{"event with observation value", "cause", `{"kind":"device_fact","fact":{"family":"entity_event","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","event_id":"evt_1","name":"pressed","value":null}}`, false},
		{"if read error", "execution", failedIf + `{"outcome":"error","failure_code":"branch_state_read_failed","evaluations":[]}}`, true},
		{"unknown failure mislabeled error", "execution", failedIf + `{"outcome":"error","failure_code":"branch_condition_unknown","evaluations":[]}}`, false},
		{"if unknown", "execution", failedIf + `{"outcome":"unknown","failure_code":"branch_condition_unknown","evaluations":` + unknown + `}}`, true},
		{"read failure mislabeled unknown", "execution", failedIf + `{"outcome":"unknown","failure_code":"branch_state_read_failed","evaluations":` + unknown + `}}`, false},
		{"admission with Trigger evidence", "admissionEvaluation", `{"evaluated_at":"2026-10-04T10:00:00Z","result":"false","nodes":[{"id":"match","kind":"trigger","result":"false","matched_trigger_ids":[]}]}`, false},
		{"invalid Event name", "fact", `{"family":"entity_event","fact_id":"fact_1","entity_id":"ent_1","emitted_at":"2026-10-04T10:00:00Z","event_id":"evt_1","name":"Pressed.With Spaces"}`, false},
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
