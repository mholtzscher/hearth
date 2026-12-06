package agenteval //nolint:testpackage // Checks StartHousehold's option handling.

import (
	"path/filepath"
	"testing"
)

func TestStartHouseholdFailsOnMissingDatabaseImage(t *testing.T) {
	t.Parallel()
	_, err := StartHousehold(t.Context(), HouseholdOptions{
		SimulatorConfig: filepath.Join("..", "..", "testdata", "agenteval", "household.simulator.yaml"),
		Dir:             t.TempDir(),
		DatabaseImage:   filepath.Join(t.TempDir(), "missing.db"),
	})
	if err == nil {
		t.Fatal("a missing database image started a household")
	}
}
