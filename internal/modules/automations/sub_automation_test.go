package automations_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestSubAutomationDefinitionStrictCodecAndLeafLimit(t *testing.T) {
	t.Parallel()
	const target = "aut_019a1b2c-3d4e-7000-8000-000000000002"
	step := `{"id":"call","kind":"sub_automation","automation_id":"` + target + `"}`
	document := func(s string) json.RawMessage {
		return json.RawMessage(`{"name":"Caller","enabled":true,"triggers":[],"steps":[` + s + `]}`)
	}
	definition, err := automations.DecodeDefinition(document(step))
	if err != nil {
		t.Fatal(err)
	}
	if _, ok := definition.Steps[0].Body.(automations.SubAutomationStep); !ok {
		t.Fatalf("step = %#v", definition.Steps[0])
	}
	encoded, err := automations.EncodeDefinition(definition)
	if err != nil || !strings.Contains(string(encoded), `"kind":"sub_automation"`) ||
		!strings.Contains(string(encoded), `"automation_id":"`+target+`"`) {
		t.Fatalf("encoded = %s, %v", encoded, err)
	}
	for _, bad := range []string{
		strings.Replace(step, `"kind":"sub_automation"`, `"kind":"invoke"`, 1),
		strings.Replace(step, target, "not-canonical", 1),
		strings.Replace(step, `}`, `,"arguments":{}}`, 1),
		strings.Replace(step, `}`, `,"output":{}}`, 1),
	} {
		if _, err = automations.DecodeDefinition(document(bad)); err == nil {
			t.Errorf("accepted %s", bad)
		}
	}
	steps := make([]string, 33)
	for i := range steps {
		steps[i] = fmt.Sprintf(`{"id":"s%d","kind":"sub_automation","automation_id":"%s"}`, i, target)
	}
	if _, err = automations.DecodeDefinition(document(strings.Join(steps, ","))); err == nil {
		t.Fatal("accepted 33 leaves")
	}
	first, second := make([]automations.Step, 17), make([]automations.Step, 16)
	for i := range first {
		first[i] = automations.Step{
			ID:   automations.StepID(fmt.Sprintf("a%d", i)),
			Body: automations.SubAutomationStep{AutomationID: target},
		}
	}
	for i := range second {
		second[i] = automations.Step{
			ID:   automations.StepID(fmt.Sprintf("b%d", i)),
			Body: automations.SubAutomationStep{AutomationID: target},
		}
	}
	definition.Steps = []automations.Step{
		{
			ID: "branch",
			Body: automations.IfStep{
				Conditions: automations.Condition{
					ID: "test",
					Body: automations.ExpressionCondition{
						Value: automations.ValueBinding{Body: automations.ExpressionValue{Source: "true"}},
					},
				},
				Then: first,
				Else: second,
			},
		},
	}
	for _, count := range []int{32, 33} {
		branch := definition.Steps[0].Body.(automations.IfStep)
		branch.Then = first[:count-len(second)]
		definition.Steps[0].Body = branch
		_, wireErr := automations.DecodeDefinition(wireDefinition(t, definition))
		_, typedErr := automations.NormalizeDefinition(definition)
		if count == 32 && (wireErr != nil || typedErr != nil) {
			t.Fatalf("32 split leaves rejected: wire=%v typed=%v", wireErr, typedErr)
		}
		if count == 33 && (!errors.Is(wireErr, automations.ErrInvalidAutomation) ||
			!errors.Is(typedErr, automations.ErrInvalidAutomation)) {
			t.Fatalf("33 split leaves: wire=%v typed=%v", wireErr, typedErr)
		}
	}
}

func TestSubAutomationExecutionCodecRejectsContradictoryEvidence(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	child := automations.RunID("arn_019a1b2c-3d4e-7000-8000-000000000004")
	skip, skipErr := automations.NewSkipID()
	if skipErr != nil {
		t.Fatal(skipErr)
	}
	for _, state := range []automations.SubAutomationExecutionState{
		automations.SubAutomationRunning{ChildRunID: child},
		automations.SubAutomationSucceeded{ChildRunID: child, CompletedAt: at},
		automations.SubAutomationRejected{CompletedAt: at, ReasonCode: "automation_busy"},
		automations.SubAutomationChildFailed{ChildRunID: child, CompletedAt: at, Outcome: automations.FailedRun{FailureCode: "invalid_command"}},
		automations.SubAutomationInterrupted{ChildRunID: child, CompletedAt: at, ReasonCode: automations.FailureCoreRestarted},
	} {
		want := automations.SubAutomationExecutionDetails{StartedAt: at, State: state}
		env, err := automations.EncodeStepExecutionDetails(want)
		if err != nil {
			t.Fatal(err)
		}
		got, err := automations.DecodeStepExecutionDetails("call", env)
		if err != nil || !reflect.DeepEqual(got, want) {
			t.Fatalf("decoded %#v, %v; want %#v", got, err, want)
		}
		rejectSubAutomationField(t, env, "output", true)
		rejectSubAutomationField(t, env, "skip_id", skip)
		if _, failed := state.(automations.SubAutomationChildFailed); failed {
			rejectSubAutomationField(t, env, "child_status", "interrupted")
			rejectSubAutomationField(t, env, "reason_code", "automation_run_interrupted")
		}
	}
	if _, err := automations.EncodeStepExecutionDetails(
		automations.SubAutomationExecutionDetails{
			StartedAt: at,
			State:     automations.SubAutomationRejected{CompletedAt: at, ReasonCode: "conditions_false"},
		},
	); err == nil {
		t.Fatal("accepted rejection without Skip")
	}
}

func rejectSubAutomationField(t *testing.T, env automations.StepExecutionEnvelope, field string, value any) {
	t.Helper()
	var payload map[string]any
	if err := json.Unmarshal(env.EvidenceJSON, &payload); err != nil {
		t.Fatal(err)
	}
	payload[field] = value
	raw, err := json.Marshal(payload)
	if err != nil {
		t.Fatal(err)
	}
	env.EvidenceJSON = raw
	if _, err = automations.DecodeStepExecutionDetails("call", env); err == nil {
		t.Fatalf("%s accepted contradictory %s: %s", env.Phase, field, raw)
	}
}
