package mcpapi_test

import (
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

const sequenceStage = `{"kind":"held_state","entity_id":"ent_01980000-0000-7000-8000-000000000001","comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":1}`

const sequenceDefinition = `{"name":"Cycle","enabled":true,"triggers":[{"id":"cycle","kind":"sequence","within_seconds":60,"stages":[` +
	sequenceStage + "," + sequenceStage + `]}],"steps":[{"kind":"delay","id":"wait","duration_ms":1}]}`

func TestSequenceToolWrites(t *testing.T) {
	t.Parallel()
	assertInvalidDefinition(
		t,
		strings.Replace(sequenceDefinition, `"kind":"held_state"`, `"id":"bad","kind":"held_state"`, 1),
		"/triggers/0/stages/0",
		"unknown_property",
	)
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	for tool, arguments := range definitionWrites(t, sequenceDefinition) {
		if result := callAutomationTool(t, session, tool, arguments); result.IsError {
			t.Fatalf("%s: %s", tool, toolErrorText(t, result))
		}
	}
	if len(recorder.creations) != 1 || len(recorder.replacements) != 1 {
		t.Fatalf("writes = %+v", recorder)
	}
	for _, definition := range []automations.Definition{recorder.creations[0], recorder.replacements[0].definition} {
		body, ok := definition.Triggers[0].Body.(automations.SequenceTrigger)
		if !ok || len(body.Stages) != 2 || body.WithinSeconds == nil || *body.WithinSeconds != 60 {
			t.Fatalf("sequence = %+v", body)
		}
	}
}

func TestSequenceToolFailures(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	recorder.saveErr = automations.ErrRevisionConflict
	recorder.getErr = errors.New("private sequence status")
	recorder.historyErr = errors.New("private sequence evidence")
	session := connectRecordingMCP(t, recorder, nil)
	args := definitionWrites(t, sequenceDefinition)["replace_automation"]
	result := callAutomationTool(t, session, "replace_automation", args)
	want := map[string]any{"failure_code": "revision_conflict", "message": "automation revision conflict"}
	if !result.IsError || !reflect.DeepEqual(exactJSONObject(t, toolErrorText(t, result)), want) ||
		!reflect.DeepEqual(decodeStructuredInto[map[string]any](t, result), want) {
		t.Fatalf("revision conflict = %+v", result)
	}
	const id = "aut_01980000-0000-7000-8000-000000000001"
	assertServerMCPFailure(t, callAutomationTool(t, session, "get_automation", map[string]any{"automation_id": id}))
	assertServerMCPFailure(t, callAutomationTool(t, session, "get_automation_history_entry", map[string]any{
		"automation_id": id, "entry_id": "ask_01980000-0000-7000-8000-000000000002",
	}))
}
