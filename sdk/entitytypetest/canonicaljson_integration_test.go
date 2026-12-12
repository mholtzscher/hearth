//go:build integration

package entitytypetest_test

import (
	"encoding/json"
	"os"
	"os/exec"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/sdk/entitytypetest"
)

const canonicalScenarioEnv = "HEARTH_ENTITYTYPETEST_CANONICAL_SCENARIO"

// TestCanonicalJSONRejectsMalformedInput protects the fatal branch generated
// tests rely on: CanonicalJSON fails instead of returning a normalized string
// when its input is not JSON. Rejection runs in a subprocess because the helper
// fails with t.Fatalf.
func TestCanonicalJSONRejectsMalformedInput(t *testing.T) {
	t.Parallel()
	if os.Getenv(canonicalScenarioEnv) != "" {
		entitytypetest.CanonicalJSON(t, json.RawMessage("{"))
		t.Fatal("malformed JSON was accepted")
		return
	}
	command := exec.Command(os.Args[0], "-test.run", "^TestCanonicalJSONRejectsMalformedInput$", "-test.count=1")
	command.Env = append(os.Environ(), canonicalScenarioEnv+"=1")
	output, err := command.CombinedOutput()
	if err == nil {
		t.Fatalf("malformed JSON passed, want failure:\n%s", output)
	}
	if !strings.Contains(string(output), "decode JSON:") {
		t.Fatalf("output does not contain %q:\n%s", "decode JSON:", output)
	}
}
