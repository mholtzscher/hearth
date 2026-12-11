//go:build e2e

package dashboards_test

import (
	"os"
	"testing"
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no dashboard journey reaches a live provider.
func TestMain(m *testing.M) {
	if err := os.Setenv("HEARTH_OPENAI_API_KEY", "test-model-api-key"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}
