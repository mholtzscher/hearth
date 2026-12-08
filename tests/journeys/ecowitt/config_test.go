package ecowitt_test

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	appecowitt "github.com/mholtzscher/hearth/adapters/ecowitt/app"
	platformconfig "github.com/mholtzscher/hearth/internal/processkit/config"
)

// examplePasskeyHex is the sanitized fixture PASSKEY. It is not a real secret.
const examplePasskeyHex = "0123456789abcdef0123456789abcdef"

// This test protects the checked-in example and fails if it stops documenting
// loopback or fake station values or drifts from the accepted field shape.
func TestLoadExampleConfig(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "configs", "ecowitt.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	// The example intentionally points at a deployment secret path, so the
	// station identity fields are verified against a temporary PASSKEY file.
	contents := strings.Replace(
		string(example), "/run/secrets/ecowitt-passkey", writeExamplePasskeyFile(t, examplePasskeyHex), 1,
	)
	value, err := platformconfig.LoadYAML[appecowitt.Config](writeExampleConfig(t, contents), true)
	if err != nil {
		t.Fatal(err)
	}
	value = appecowitt.NormalizeConfig(value)
	if err = value.Validate(); err != nil {
		t.Fatal(err)
	}
	if value.AdapterID != "ecowitt" {
		t.Fatalf("adapter_id = %q, want ecowitt", value.AdapterID)
	}
	if value.MQTT.URL != "tcp://127.0.0.1:1883" {
		t.Fatalf("mqtt.url = %q, want tcp://127.0.0.1:1883", value.MQTT.URL)
	}
	if value.MQTT.Topic != "ecowitt/943cc64457a7" {
		t.Fatalf("mqtt.topic = %q", value.MQTT.Topic)
	}
	if value.Station.GatewayName != "Weather Station Gateway" ||
		value.Station.OutdoorArrayName != "Outdoor Weather Array" {
		t.Fatalf("station names = %#v", value.Station)
	}
	if value.Station.UploadIntervalSeconds != 16 {
		t.Fatalf("upload_interval_seconds = %d", value.Station.UploadIntervalSeconds)
	}
}

func writeExampleConfig(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "config.yaml")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}

func writeExamplePasskeyFile(t *testing.T, contents string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "passkey")
	if err := os.WriteFile(path, []byte(contents), 0o600); err != nil {
		t.Fatal(err)
	}
	return path
}
