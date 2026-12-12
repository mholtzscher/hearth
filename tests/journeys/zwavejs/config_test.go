package zwavejs_test

import (
	"os"
	"path/filepath"
	"testing"

	zwavejsapp "github.com/mholtzscher/hearth/adapters/zwavejs/app"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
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

func writeExampleConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "zwavejs.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
