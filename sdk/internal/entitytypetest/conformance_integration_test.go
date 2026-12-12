//go:build integration

package entitytypetest_test

import (
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/sdk/internal/entitytypetest"
)

const runnerScenarioEnv = "HEARTH_ENTITYTYPETEST_SCENARIO"

// This test protects strict runner rejection and fails if a malformed,
// incomplete, or deliberately wrong probe input passes silently. Rejection runs
// in a subprocess because the runner calls FailNow on broken input.
func TestContractRunnerRejections(t *testing.T) {
	t.Parallel()
	if scenario := os.Getenv(runnerScenarioEnv); scenario != "" {
		runRunnerScenario(t, scenario)
		return
	}
	for _, scenario := range runnerScenarios() {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			command := exec.Command(os.Args[0], "-test.run", "^TestContractRunnerRejections$", "-test.count=1")
			command.Env = append(os.Environ(), runnerScenarioEnv+"="+scenario.name)
			output, err := command.CombinedOutput()
			if err == nil {
				t.Fatalf("scenario %s passed, want failure:\n%s", scenario.name, output)
			}
			if !strings.Contains(string(output), scenario.want) {
				t.Fatalf("scenario %s output does not contain %q:\n%s", scenario.name, scenario.want, output)
			}
		})
	}
}

func runRunnerScenario(t *testing.T, name string) {
	t.Helper()
	for _, scenario := range runnerScenarios() {
		if scenario.name != name {
			continue
		}
		examples, probe := scenario.mutate([]byte(fixedContractExamples), fixedContractProbe())
		entitytypetest.RunContractExamples(t, examples, probe)
		t.Fatalf("scenario %s unexpectedly passed", name)
		return
	}
	t.Fatalf("unknown runner scenario %q", name)
}
