package esphome_test

import (
	"os"
	"path/filepath"
	"testing"

	esphomeapp "github.com/mholtzscher/hearth/adapters/esphome/app"
	platformconfig "github.com/mholtzscher/hearth/internal/process/config"
)

const exampleConfigPath = "../../../configs/esphome.example.yaml"

// TestLoadExampleConfig protects the shipped example and fails if it stops
// documenting discovery, the blocklist, or its two keyed devices.
func TestLoadExampleConfig(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	value, err := platformconfig.LoadYAML[esphomeapp.Config](
		writeExampleConfig(t, string(example)),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	if err = value.Validate(); err != nil {
		t.Fatal(err)
	}
	if value.AdapterID != "esphome" || value.NATSURL != "nats://127.0.0.1:4222" {
		t.Fatalf("adapter identity = %#v", value)
	}
	if !value.Discovery.Enabled || value.Discovery.AllowInsecurePlaintext {
		t.Fatalf("discovery = %#v", value.Discovery)
	}
	if len(value.Blocklist) != 1 || value.Blocklist[0] != "02:00:00:00:00:03" {
		t.Fatalf("blocklist = %#v", value.Blocklist)
	}
	if len(value.Devices) != 2 {
		t.Fatalf("devices = %#v", value.Devices)
	}
	if first := value.Devices[0]; first.MAC != "02:00:00:00:00:01" ||
		first.EncryptionKeyFile != "/run/secrets/esphome/freezer" {
		t.Fatalf("first device = %#v", first)
	}
	if second := value.Devices[1]; second.MAC != "02:00:00:00:00:02" ||
		len(second.Include) != 1 || second.Include[0] != "sensor/Uptime" ||
		len(second.Exclude) != 1 || second.Exclude[0] != "light/RGB Light" {
		t.Fatalf("second device = %#v", second)
	}
}

func writeExampleConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "esphome.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
