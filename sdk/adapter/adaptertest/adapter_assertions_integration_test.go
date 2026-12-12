//go:build integration

package adaptertest_test

import (
	"errors"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest"
)

const assertionScenarioEnv = "HEARTH_ADAPTERTEST_SCENARIO"

// TestAssertionsFailOnUnmetContracts protects the fatal wrappers: both
// RequireValidationError and ParseAdapterTime must fail the test, naming the action or
// field, when their contract is unmet. Rejection runs in a subprocess because
// the wrappers fail with t.Fatalf.
func TestAssertionsFailOnUnmetContracts(t *testing.T) {
	t.Parallel()
	if scenario := os.Getenv(assertionScenarioEnv); scenario != "" {
		switch scenario {
		case "validation-error":
			adaptertest.RequireValidationError(t, errors.New("plain failure"), "reject support-incompatible State")
		case "time-utc":
			adaptertest.ParseAdapterTime(t, "adapter received time", "2026-03-10T14:30:00+01:00")
		default:
			t.Fatalf("unknown scenario %q", scenario)
		}
		t.Fatalf("scenario %s unexpectedly passed", scenario)
		return
	}
	scenarios := []struct{ name, want string }{
		{
			name: "validation-error",
			want: "reject support-incompatible State: expected adapter validation error",
		},
		{
			name: "time-utc",
			want: `adapter received time "2026-03-10T14:30:00+01:00" is not formatted as UTC`,
		},
	}
	for _, scenario := range scenarios {
		t.Run(scenario.name, func(t *testing.T) {
			t.Parallel()
			command := exec.Command(os.Args[0], "-test.run", "^TestAssertionsFailOnUnmetContracts$", "-test.count=1")
			command.Env = append(os.Environ(), assertionScenarioEnv+"="+scenario.name)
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
