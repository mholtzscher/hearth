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

func TestCapturedBinarySensorsReportDeclaredOnAsTrue(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		fixture, ieee string
		keys          []string
		key, name     string
		want          bool
		oppositeRaw   string
	}{
		{
			fixture: "mccgq11lm", ieee: "0x00124b0024abcd06",
			keys: []string{"battery", "contact", "linkquality"},
			key:  "contact", name: "Contact Open", want: false, oppositeRaw: "false",
		},
		{
			fixture: "sjcgq11lm", ieee: "0x00124b0024abcd07",
			keys: []string{"battery", "water_leak", "linkquality"},
			key:  "water_leak", name: "Water Leak", want: false, oppositeRaw: "true",
		},
		{
			fixture: "mct-340e", ieee: "0x00124b0024abcd08",
			keys: []string{"temperature", "battery", "contact", "linkquality"},
			key:  "contact", name: "Contact Open", want: true, oppositeRaw: "true",
		},
		{
			fixture: "f-mlt-us-2", ieee: "0x00124b0024abcd09",
			keys: []string{"temperature", "battery", "contact", "linkquality"},
			key:  "contact", name: "Contact Open", want: false, oppositeRaw: "false",
		},
		{
			fixture: "3rvs01031z", ieee: "0x00124b0024abcd0a",
			keys: []string{"battery", "vibration", "linkquality"},
			key:  "vibration", name: "Vibration", want: false, oppositeRaw: "true",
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
			plan := contractPlansByKey(device.Entities)[test.key]
			want := adapter.EntityDescriptor{
				Key: test.key, Name: test.name, ExternalID: test.ieee + "/root/" + test.key,
				Type:    "hearth.binarysensor/v1",
				Support: json.RawMessage(`{"state":{},"operations":{}}`),
			}
			if !reflect.DeepEqual(plan.Descriptor, want) {
				t.Fatalf("descriptor = %#v, want %#v", plan.Descriptor, want)
			}
			if !slices.Equal(plan.StateProperties, []string{test.key}) ||
				len(plan.GetProperties) != 0 || plan.TranslateCommand != nil {
				t.Fatalf("expected publish-only %s plan, got %#v", test.key, plan)
			}

			checkCapturedBinaryState(t, device, test.fixture, test.key, test.want)
			opposite := contractDecode(t, plan, test.key, test.oppositeRaw)
			if opposite.semantic != !test.want {
				t.Fatalf("%s raw %s = %v, want %t", test.key, test.oppositeRaw, opposite.semantic, !test.want)
			}
		})
	}
}

func checkCapturedBinaryState(t *testing.T, device discoveredDevice, fixture, key string, want bool) {
	t.Helper()
	payload := readFixture(t, "state-"+fixture+".json")
	states, issues, err := decodeDeviceState(payload, bindPlans(device.Entities), time.Unix(1, 0).UTC())
	if err != nil || len(issues) != 0 {
		t.Fatalf("captured State: err = %v, issues = %#v", err, issues)
	}
	index := slices.IndexFunc(states, func(state decodedState) bool {
		return state.entityID == "entity-"+key
	})
	if index < 0 {
		t.Fatalf("missing %s State", key)
	}
	report := states[index].report
	if report.semantic != want || string(report.Observation.Value) != strconv.FormatBool(want) {
		t.Fatalf("captured %s = %#v, want %t", key, report, want)
	}
}
