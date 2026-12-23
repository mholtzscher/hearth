package zigbee2mqtt //nolint:testpackage // Tests exercise package-private discovery and decoding.

// Fixture provenance: the paired bridge-devices and state files below come
// from a Zigbee2MQTT 2.14.4 frontend state download on 2026-12-18 from the
// production PoE network (Home Assistant Zigbee2MQTT app, EZSP coordinator).
// They cover Aqara MCCGQ11LM and SJCGQ11LM, Visonic MCT-340 E, SmartThings
// F-MLT-US-2 (build R743_#60), and Third Reality 3RVS01031Z (build v1.00.55).
// Sanitization replaced IEEE addresses, friendly names, and descriptions,
// removed endpoint cluster and binding metadata, and dropped last_seen and
// update from State. Exposes and remaining State values are verbatim.

import (
	"encoding/json"
	"reflect"
	"slices"
	"strconv"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

type capturedBinarySensor struct {
	key, name, property string
	kind                string
	want                bool
	oppositeRaw         string
}

func TestCapturedBinarySensorsReportDeclaredOnAsTrue(t *testing.T) {
	t.Parallel()
	batteryLow := capturedBinarySensor{
		key: "batterylow", name: "Battery Low", property: "battery_low", want: false, oppositeRaw: "true",
	}
	tamper := capturedBinarySensor{
		key: "tamper", name: "Tamper", property: "tamper", want: false, oppositeRaw: "true",
	}
	for _, test := range []struct {
		fixture, ieee string
		keys          []string
		sensors       []capturedBinarySensor
	}{
		{
			fixture: "mccgq11lm", ieee: "0x00124b0024abcd06",
			keys: []string{"battery", "contact", "linkquality"},
			sensors: []capturedBinarySensor{
				{key: "contact", name: "Contact Open", property: "contact", kind: "contact", want: false, oppositeRaw: "false"},
			},
		},
		{
			fixture: "sjcgq11lm", ieee: "0x00124b0024abcd07",
			keys: []string{"battery", "waterleak", "batterylow", "linkquality"},
			sensors: []capturedBinarySensor{
				{key: "waterleak", name: "Water Leak", property: "water_leak", want: false, oppositeRaw: "true"},
				batteryLow,
			},
		},
		{
			fixture: "mct-340e", ieee: "0x00124b0024abcd08",
			keys: []string{"temperature", "battery", "contact", "batterylow", "tamper", "linkquality"},
			sensors: []capturedBinarySensor{
				{key: "contact", name: "Contact Open", property: "contact", kind: "contact", want: true, oppositeRaw: "true"},
				batteryLow,
				tamper,
			},
		},
		{
			fixture: "f-mlt-us-2", ieee: "0x00124b0024abcd09",
			keys: []string{"temperature", "battery", "contact", "batterylow", "tamper", "linkquality"},
			sensors: []capturedBinarySensor{
				{key: "contact", name: "Contact Open", property: "contact", kind: "contact", want: false, oppositeRaw: "false"},
				batteryLow,
				tamper,
			},
		},
		{
			fixture: "3rvs01031z", ieee: "0x00124b0024abcd0a",
			keys: []string{"battery", "vibration", "linkquality"},
			sensors: []capturedBinarySensor{
				{key: "vibration", name: "Vibration", property: "vibration", kind: "vibration", want: false, oppositeRaw: "true"},
			},
		},
	} {
		t.Run(test.fixture, func(t *testing.T) {
			t.Parallel()
			device := mustDiscoveredFixtureDevice(t, "bridge-devices-"+test.fixture+".json")
			if kind := device.Registration.Device.Kind; kind != "sensor" {
				t.Fatalf("Device kind = %q, want sensor", kind)
			}
			if keys := entityKeys(device.Entities); !slices.Equal(keys, test.keys) {
				t.Fatalf("Entity keys = %v, want %v", keys, test.keys)
			}
			plans := contractPlansByKey(device.Entities)
			payload := readFixture(t, "state-"+test.fixture+".json")
			states, issues, err := decodeDeviceState(payload, bindPlans(device.Entities), time.Unix(1, 0).UTC())
			if err != nil || len(issues) != 0 {
				t.Fatalf("captured State: err = %v, issues = %#v", err, issues)
			}
			for _, sensor := range test.sensors {
				checkCapturedBinarySensor(t, test.ieee, plans[sensor.key], states, sensor)
			}
		})
	}
}

func checkCapturedBinarySensor(
	t *testing.T, ieee string, plan entityPlan, states []decodedState, sensor capturedBinarySensor,
) {
	t.Helper()
	want := adapter.EntityDescriptor{
		Key: sensor.key, Name: sensor.name, ExternalID: ieee + "/root/" + sensor.key,
		Type:    "hearth.binarysensor/v1",
		Support: json.RawMessage(`{"state":{},"operations":{}}`),
	}
	if sensor.kind != "" {
		want.Support = json.RawMessage(`{"state":{"binary_kind":"` + sensor.kind + `"},"operations":{}}`)
	}
	if !reflect.DeepEqual(plan.Descriptor, want) {
		t.Fatalf("descriptor = %#v, want %#v", plan.Descriptor, want)
	}
	if !slices.Equal(plan.StateProperties, []string{sensor.property}) ||
		len(plan.GetProperties) != 0 || plan.TranslateCommand != nil {
		t.Fatalf("expected publish-only %s plan, got %#v", sensor.key, plan)
	}

	index := slices.IndexFunc(states, func(state decodedState) bool {
		return state.entityID == "entity-"+sensor.key
	})
	if index < 0 {
		t.Fatalf("missing %s State", sensor.key)
	}
	report := states[index].report
	if report.semantic != sensor.want || string(report.Observation.Value) != strconv.FormatBool(sensor.want) {
		t.Fatalf("captured %s = %#v, want %t", sensor.key, report, sensor.want)
	}
	opposite := contractDecode(t, plan, sensor.property, sensor.oppositeRaw)
	if opposite.semantic != !sensor.want || string(opposite.Observation.Value) != strconv.FormatBool(!sensor.want) {
		t.Fatalf("%s raw %s = %v, want %t", sensor.key, sensor.oppositeRaw, opposite.semantic, !sensor.want)
	}
}
