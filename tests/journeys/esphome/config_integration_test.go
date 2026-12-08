//go:build integration

package esphome_test

import (
	"encoding/base64"
	"os"
	"path/filepath"
	"strings"
	"testing"

	esphomeapp "github.com/mholtzscher/hearth/adapters/esphome/app"
	"github.com/mholtzscher/hearth/internal/processkit/cmdtest"
	platformconfig "github.com/mholtzscher/hearth/internal/processkit/config"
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

// TestExampleCLIStartup runs the shipped CLI against the shipped example. The
// deployment secret is replaced with a temporary key, while the NATS URL comes
// from the environment so the real configuration precedence is exercised.
func TestExampleCLIStartup(t *testing.T) {
	example, err := os.ReadFile(exampleConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	keyPath := filepath.Join(t.TempDir(), "key")
	key := base64.StdEncoding.EncodeToString(make([]byte, 32))
	if err = os.WriteFile(keyPath, []byte(key), 0o600); err != nil {
		t.Fatal(err)
	}
	contents := strings.Replace(string(example), "/run/secrets/esphome/freezer", keyPath, 1)
	t.Setenv("HEARTH_ADAPTER_ESPHOME_NATS_URL", cmdtest.StartProcessNATS(t))
	binary := cmdtest.Build(t, "../../../adapters/esphome/cmd/hearth-adapter-esphome")
	cmdtest.CheckStartupCancellation(t, binary, contents, "hearth-adapter-esphome")
}

func writeExampleConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "esphome.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
