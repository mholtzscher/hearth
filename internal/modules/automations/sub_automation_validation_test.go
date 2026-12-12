package automations_test

import (
	"context"
	"errors"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

type missingSubAutomation struct {
	referenceValidationWrites

	lookups []automations.AutomationID
}

func (repo *missingSubAutomation) GetAutomation(
	_ context.Context,
	id automations.AutomationID,
) (automations.Record, error) {
	repo.lookups = append(repo.lookups, id)
	return automations.Record{}, automations.ErrAutomationNotFound
}

func TestSubAutomationSaveRejectsMissingTargetInNestedArm(t *testing.T) {
	t.Parallel()
	repo := &missingSubAutomation{}
	service := automations.NewService(repo, newScriptedDevices(), runtimeTestDependencies())
	missing, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	definition := runtimeDefinition(t, 1)
	definition.Steps = []automations.Step{{ID: "branch", Body: automations.IfStep{
		Conditions: automations.Condition{
			ID: "condition",
			Body: automations.ExpressionCondition{
				Value: automations.ValueBinding{Body: automations.ExpressionValue{Source: "true"}},
			},
		},
		Then: definition.Steps,
		Else: []automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: missing}}},
	}}}
	_, createErr := service.CreateAutomation(t.Context(), definition)
	_, replaceErr := service.ReplaceAutomation(t.Context(), "aut_01980000-0000-7000-8000-000000000001", 1, definition)
	for _, err := range []error{createErr, replaceErr} {
		var invalid *automations.DefinitionError
		if !errors.As(err, &invalid) || len(invalid.Issues) != 1 ||
			invalid.Issues[0].Path != "/steps/0/else/0/automation_id" {
			t.Fatalf("error = %#v, want located missing target", err)
		}
	}
	if repo.writes != 0 || !slices.Equal(repo.lookups, []automations.AutomationID{missing, missing}) {
		t.Fatalf("lookups = %v, writes = %d", repo.lookups, repo.writes)
	}
}
