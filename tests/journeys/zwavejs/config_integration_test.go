//go:build integration

package zwavejs_test

import (
	"os"
	"path/filepath"
	"testing"

	zwavejsapp "github.com/mholtzscher/hearth/adapters/zwavejs/app"
	"github.com/mholtzscher/hearth/internal/processkit/cmdtest"
	platformconfig "github.com/mholtzscher/hearth/internal/processkit/config"
)

const exampleConfigPath = "../../../configs/zwavejs.example.yaml"

// TestLoadExampleConfig protects the shipped example and fails if it stops
// documenting the trusted loopback endpoint.
func TestLoadExampleConfig(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	value, err := platformconfig.LoadYAML[zwavejsapp.Config](
		writeExampleConfig(t, string(example)),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = value.Validate(); err != nil {
		t.Fatal(err)
	}
	if value.AdapterID != "zwavejs" || value.NATSURL != "nats://127.0.0.1:4222" ||
		value.ZWaveJS.URL != "ws://127.0.0.1:3000" {
		t.Fatalf("example config = %#v", value)
	}
}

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

func writeExampleConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "zwavejs.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
