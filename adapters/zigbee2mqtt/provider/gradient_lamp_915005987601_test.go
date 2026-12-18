package zigbee2mqtt //nolint:testpackage // Exercises package-private discovery and Command translation.

// Fixture provenance: live Zigbee2MQTT 2.14.4 bridge/devices capture on wanda
// (2026-12-18, EmberZNet coordinator), Philips 915005987601 "Hue Gradient
// Signe floor lamp (black)", software_build_id 1.163.5. Sanitization replaced
// the IEEE address, friendly name and description and dropped endpoint cluster
// and binding metadata. Exposes are verbatim. The lamp publishes no retained
// State and neither action has State, so there is no State fixture.

import (
	"encoding/json"
	"reflect"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

const gradientLampFixture = "bridge-devices-915005987601.json"

// Effect has access 3 and follows Gradient Scene in the capture. Both must
// survive discovery in planner order with every trigger name in wire order.
func TestDiscoverCapturedGradientLamp915005987601(t *testing.T) {
	t.Parallel()
	device := mustDiscoveredFixtureDevice(t, gradientLampFixture)
	if kind := device.Registration.Device.Kind; kind != "light" {
		t.Fatalf("Device kind = %q, want light", kind)
	}
	keys := []string{
		"power", "brightness", "colortemp", "colorxy", "colorhs", "colormode",
		"startupcolortemp", "poweronbehavior", "effect", "gradientscene", "linkquality",
	}
	if got := entityKeys(device.Entities); !slices.Equal(got, keys) {
		t.Fatalf("Entity keys = %v, want %v", got, keys)
	}
	want := []adapter.EntityDescriptor{
		{
			Key: "effect", ExternalID: "0x00124b0024abcd0b/root/effect", Name: "Effect",
			Type: "hearth.enumaction/v1",
			Support: json.RawMessage(
				`{"state":{},"operations":{"trigger":{"values":["blink","breathe","okay","channel_change","candle","fireplace","colorloop","sunset","sunrise","sparkle","opal","glisten","underwater","cosmos","sunbeam","enchant","none","finish_effect","stop_effect","stop_hue_effect"]}}}`,
			),
		},
		{
			Key: "gradientscene", ExternalID: "0x00124b0024abcd0b/root/gradientscene", Name: "Gradient Scene",
			Type: "hearth.enumaction/v1",
			Support: json.RawMessage(
				`{"state":{},"operations":{"trigger":{"values":["blossom","crocus","precious","narcissa","beginnings","first_light","horizon","valley_dawn","sunflare","emerald_flutter","memento","resplendent","scarlet_dream","lovebirds","smitten","glitz_and_glam","promise","ruby_romance","city_of_love","honolulu","savanna_sunset","golden_pond","runy_glow","tropical_twilight","miami","cancun","rio","chinatown","ibiza","osaka","tokyo","motown","fairfax","galaxy","starlight","blood moon","artic_aurora","moonlight","nebula","sundown","blue_lagoon","palm_beach","lake_placid","mountain_breeze","lake_mist","ocean_dawn","frosty_dawn","sunday_morning","emerald_isle","spring_blossom","midsummer_sun","autumn_gold","spring_lake","winter_mountain","midwinter","amber_bloom","lily","painted_sky","winter_beauty","orange_fields","forest_adventure","blue_planet","soho","vapor_wave","magneto","tyrell","disturbia","hal","golden_star","under_the_tree","silent_night","rosy_sparkle","festive_fun","colour_burst","crystalline"]}}}`,
			),
		},
	}
	for _, descriptor := range want {
		index := slices.Index(keys, descriptor.Key)
		if got := device.Registration.Entities[index]; !reflect.DeepEqual(got, descriptor) {
			t.Fatalf("%s descriptor = %#v, want %#v", descriptor.Key, got, descriptor)
		}
		if device.Entities[index].StatePolicy != entityStateless {
			t.Fatalf("%s must ignore published State", descriptor.Key)
		}
	}
}

func TestCapturedGradientSceneTrigger(t *testing.T) {
	t.Parallel()
	device := mustDiscoveredFixtureDevice(t, gradientLampFixture)
	byKey := make(map[string]runtimeEntity)
	for _, entity := range bindPlans(device.Entities) {
		byKey[entity.plan.Descriptor.Key] = entity
	}
	payload, plan, err := translateBulb(t, byKey, "gradientscene", "trigger", `{"name":"blossom"}`)
	if err != nil {
		t.Fatal(err)
	}
	if string(payload) != `{"gradient_scene":"blossom"}` {
		t.Fatalf("/set payload = %s", payload)
	}
	if plan.Outcome != plannedDispatched || len(plan.GetProperties) != 0 || plan.Matches != nil {
		t.Fatalf("unexpected Gradient Scene plan: %#v", plan)
	}
	if _, _, err = translateBulb(t, byKey, "gradientscene", "trigger", `{"name":"unknown"}`); err == nil {
		t.Fatal("accepted an unknown gradient scene")
	}
}
