//go:build integration

package automations_test

import (
	"errors"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestFunctionDefinitionRejectsNestedElseWithoutChangingRevision(t *testing.T) {
	t.Parallel()
	stub := &scriptedFunctions{}
	deps := runtimeTestDependencies()
	deps.Functions = stub
	service, _ := newRuntimeService(t, newScriptedDevices(), deps)
	definition := branchingFixture(t)
	definition.Steps = []automations.Step{{ID: "branch", Body: automations.IfStep{
		Conditions: triggerPredicate(
			"a",
		),
		Then: []automations.Step{{ID: "wait", Body: automations.DelayStep{DurationMS: 1}}},
		Else: []automations.Step{functionNode(t, "unselected")},
	}}}
	created := createRuntimeAutomation(t, service, definition)
	stub.validationErr = adapters.ErrFunctionNotFound
	_, err := service.ReplaceAutomation(t.Context(), created.ID, created.Revision, definition)
	reference, ok := errors.AsType[*automations.FunctionReferenceError](err)
	if !ok || reference.StepID != "unselected" || reference.Path != "/steps/0/else/0" {
		t.Fatalf("nested Else rejection = %#v, error = %v", reference, err)
	}
	retained, err := service.GetAutomation(t.Context(), created.ID)
	if err != nil || retained.Revision != created.Revision {
		t.Fatalf("failed replacement changed revision: %#v %v", retained, err)
	}
}
