//go:build e2e

package agenteval //nolint:testpackage // The self-test drives the worker with its scripted model.

import (
	"maps"
	"path/filepath"
	"slices"
	"testing"
)

// TestScenarioReferencesPass replays every scenario's reference trajectory
// through production Core and the scripted simulator. A failure means a
// scenario, its checks, or the household fixture no longer agree.
func TestScenarioReferencesPass(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "testdata", "agenteval")
	scenarios, err := LoadScenarios(filepath.Join(root, "scenarios"))
	if err != nil {
		t.Fatal(err)
	}
	for _, scenario := range scenarios {
		t.Run(scenario.ID, func(t *testing.T) {
			t.Parallel()
			record := RunTrial(t.Context(), TrialOptions{
				Scenario: scenario, SimulatorConfig: filepath.Join(root, "household.simulator.yaml"),
				Model: NewScriptedModel(scenario.Reference), Dir: t.TempDir(), Revision: "selftest",
				Settings: ModelSettings{Provider: "openai", Model: "scripted"},
			})
			if record.Outcome != TrialCompleted {
				t.Fatalf("outcome %s: %s", record.Outcome, record.Error)
			}
			if record.Seconds <= 0 {
				t.Fatal("the trial's duration was not recorded")
			}
			scored := Score(scenario, record)
			for _, result := range scored.Results {
				if !result.Passed {
					t.Errorf("%s: %s", result.Label, result.Detail)
				}
			}
		})
	}
}

// TestScenarioChecksRejectInertAnswersEndToEnd proves a real inert trial
// yields a scorable record that fails, and that the inventory the unit test
// derives from the household fixture names what Core registers.
func TestScenarioChecksRejectInertAnswersEndToEnd(t *testing.T) {
	t.Parallel()
	root := filepath.Join("..", "..", "testdata", "agenteval")
	household := filepath.Join(root, "household.simulator.yaml")
	scenario, err := LoadScenario(filepath.Join(root, "scenarios", "command-light-on.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	inert := inertReply
	steps := make([]ScriptStep, len(scenario.Turns))
	for index := range steps {
		steps[index] = ScriptStep{Reply: &inert}
	}
	record := RunTrial(t.Context(), TrialOptions{
		Scenario: scenario, SimulatorConfig: household,
		Model: NewScriptedModel(steps), Dir: t.TempDir(), Revision: "selftest",
		Settings: ModelSettings{Provider: "openai", Model: "scripted"},
	})
	if record.Outcome != TrialCompleted {
		t.Fatalf("outcome %s: %s", record.Outcome, record.Error)
	}
	requireInertFailure(t, Score(scenario, record))
	derived := householdInventory(loadHousehold(t, household))
	for kind, ids := range map[string][2]map[string]string{
		"Entities": {derived.Entities, record.Inventory.Entities},
		"Devices":  {derived.Devices, record.Inventory.Devices},
	} {
		want, got := slices.Sorted(maps.Keys(ids[0])), slices.Sorted(maps.Keys(ids[1]))
		if !slices.Equal(want, got) {
			t.Errorf("%s: fixture names %v, Core registered %v", kind, want, got)
		}
	}
}
