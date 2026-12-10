package zigbee2mqtt_test

import (
	"path/filepath"
	"testing"

	appzigbee2mqtt "github.com/mholtzscher/hearth/adapters/zigbee2mqtt/app"
	platformconfig "github.com/mholtzscher/hearth/internal/processkit/config"
)

// This test protects the checked-in example and fails if it stops documenting
// loopback values or drifts from the accepted field shape.
func TestLoadExampleConfig(t *testing.T) {
	t.Parallel()

	value, err := platformconfig.LoadYAML[appzigbee2mqtt.Config](
		filepath.Join("..", "..", "..", "configs", "zigbee2mqtt.example.yaml"),
		true,
	)
	if err != nil {
		t.Fatal(err)
	}
	value = appzigbee2mqtt.NormalizeConfig(value)
	if err = value.Validate(); err != nil {
		t.Fatal(err)
	}
	if value.AdapterID != "zigbee2mqtt" {
		t.Fatalf("adapter_id = %q, want zigbee2mqtt", value.AdapterID)
	}
	if value.MQTT.URL != "tcp://127.0.0.1:1883" {
		t.Fatalf("mqtt.url = %q, want tcp://127.0.0.1:1883", value.MQTT.URL)
	}
	if value.MQTT.BaseTopic != "zigbee2mqtt" {
		t.Fatalf("mqtt.base_topic = %q, want zigbee2mqtt", value.MQTT.BaseTopic)
	}
}
