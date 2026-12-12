//go:build integration

package zwavejs_test

import (
	"os"
	"testing"

	"github.com/mholtzscher/hearth/internal/process/cmdtest"
)

// TestExampleCLIStartup runs the shipped CLI against the shipped example while
// the environment supplies the test broker, exercising configuration
// precedence without rewriting the example.
func TestExampleCLIStartup(t *testing.T) {
	example, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("HEARTH_ADAPTER_ZWAVEJS_NATS_URL", cmdtest.StartProcessNATS(t))
	binary := cmdtest.Build(t, "../../../adapters/zwavejs/cmd/hearth-adapter-zwavejs")
	cmdtest.CheckStartupCancellation(t, binary, string(example), "hearth-adapter-zwavejs")
}
