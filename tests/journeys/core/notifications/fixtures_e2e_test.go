//go:build e2e

package notifications_test

import (
	"os"
	"testing"
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no notifications journey reaches a model provider.
func TestMain(m *testing.M) {
	if err := os.Setenv("HEARTH_OPENAI_API_KEY", "test-model-api-key"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}
