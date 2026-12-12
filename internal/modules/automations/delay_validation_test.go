package automations_test

import (
	"errors"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestServiceRejectsMalformedTypedDelaysBeforePersistence(t *testing.T) {
	t.Parallel()
	cases := map[string][]automations.Step{
		"duplicate ID":      {delayNode("wait", 1), delayNode("wait", 2)},
		"empty sequence":    nil,
		"too many children": commandSequence(delayNode("wait", 1), "wait", 33),
	}
	for name, body := range invalidDelayBodies() {
		cases[name] = []automations.Step{{ID: "wait", Body: body}}
	}
	for name, steps := range cases {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			repository := &referenceValidationWrites{}
			service := automations.NewService(repository, newScriptedDevices(), runtimeTestDependencies())
			definition := branchingFixture(t)
			definition.Steps = steps
			_, createErr := service.CreateAutomation(t.Context(), definition)
			_, replaceErr := service.ReplaceAutomation(
				t.Context(),
				"aut_01980000-0000-7000-8000-000000000001",
				1,
				definition,
			)
			for _, err := range []error{createErr, replaceErr} {
				if !errors.Is(err, automations.ErrInvalidAutomation) {
					t.Fatalf("invalid delay error = %v", err)
				}
			}
			if repository.writes != 0 {
				t.Fatalf("malformed input reached persistence: %d writes", repository.writes)
			}
		})
	}
}
