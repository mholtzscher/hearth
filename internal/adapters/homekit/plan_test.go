package homekit_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/adapters/homekit"
)

func TestDefaultAccessoryRolesUseCanonicalEntityTypes(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		deviceKind string
		kind       homekit.AccessoryKind
		entities   []homekit.Entity
		roles      []homekit.RoleAssignment
	}{
		{"light", homekit.KindLightbulb,
			[]homekit.Entity{entity("level", "hearth.brightness/v1"), entity("power", "hearth.power/v1")},
			[]homekit.RoleAssignment{{EntityID: "power", Role: "on"}, {EntityID: "level", Role: "brightness"}}},
		{"lock", homekit.KindLock, []homekit.Entity{entity("lock", "hearth.lock/v1")},
			[]homekit.RoleAssignment{{EntityID: "lock", Role: "lock"}}},
		{"cover", homekit.KindWindowCovering, []homekit.Entity{entity("cover", "hearth.cover/v1")},
			[]homekit.RoleAssignment{{EntityID: "cover", Role: "position"}}},
		{"thermostat", homekit.KindThermostat, []homekit.Entity{entity("hvac", "hearth.thermostat/v1")},
			[]homekit.RoleAssignment{{EntityID: "hvac", Role: "thermostat"}}},
		{"sensor", homekit.KindSensor,
			[]homekit.Entity{entity("temp", "hearth.temperature/v1"), entity("humidity", "hearth.relativehumidity/v1")},
			[]homekit.RoleAssignment{{EntityID: "temp", Role: "temperature"}, {EntityID: "humidity", Role: "humidity"}}},
		{"relay", homekit.KindSwitch,
			[]homekit.Entity{entity("right", "hearth.power/v1"), entity("left", "hearth.power/v1")},
			[]homekit.RoleAssignment{{EntityID: "left", Role: "on"}, {EntityID: "right", Role: "on"}}},
	} {
		t.Run(tc.deviceKind, func(t *testing.T) {
			t.Parallel()
			device := homekit.Device{ID: "device", Kind: tc.deviceKind}
			proposal := homekit.Propose(device, tc.entities, "")
			assert.Equal(t, tc.kind, proposal.Kind)
			assert.Empty(t, proposal.Unresolved)
			assert.Equal(t, tc.roles, proposal.Assigned)
			require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
				DeviceID: device.ID, Kind: proposal.Kind, Entities: proposal.Assigned,
			}, inventory(device, tc.entities)))
		})
	}
}

func TestLightColorRolePrefersHueSaturationThenRGBThenXY(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "light"}
	power, hs, rgb, xy := entity("power", "hearth.power/v1"), entity("hs", "hearth.colorhs/v1"),
		entity("rgb", "hearth.colorrgb/v1"), entity("xy", "hearth.colorxy/v1")
	for _, tc := range []struct {
		name     string
		color    []homekit.Entity
		chosen   string
		unmapped []string
	}{
		{"RGB only", []homekit.Entity{rgb}, "rgb", nil},
		{"XY only", []homekit.Entity{xy}, "xy", nil},
		{"HS and RGB", []homekit.Entity{hs, rgb}, "hs", []string{"rgb"}},
		{"HS and XY, as Zigbee2MQTT plans", []homekit.Entity{hs, xy}, "hs", []string{"xy"}},
		{"RGB and XY", []homekit.Entity{rgb, xy}, "rgb", []string{"xy"}},
	} {
		proposal := homekit.Propose(device, append([]homekit.Entity{power}, tc.color...), "")
		assert.Empty(t, proposal.Unresolved, tc.name)
		assert.Equal(t, []homekit.RoleAssignment{{EntityID: "power", Role: "on"}, {EntityID: tc.chosen, Role: "color"}},
			proposal.Assigned, tc.name)
		assert.Equal(t, tc.unmapped, proposal.Unmapped, tc.name)
	}

	explicit := []homekit.RoleAssignment{{EntityID: "power", Role: "on"}, {EntityID: "xy", Role: "color"}}
	require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindLightbulb, Entities: explicit,
	}, inventory(device, []homekit.Entity{power, hs, rgb, xy})), "an explicit assignment overrides the preference")
}

func TestAirPurifierRequiresExplicitControlAssignments(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "air-purifier"}
	particles := entity("particles", "hearth.numericsensor/v1")
	particles.Support = json.RawMessage(`{"state":{"quantity_kind":"particulate_matter","unit":"µg/m³"}}`)
	filter := entity("filter", "hearth.numericsensor/v1")
	filter.Support = json.RawMessage(`{"state":{"unit":"%"}}`)
	entities := []homekit.Entity{
		entity("power", "hearth.power/v1"), entity("display", "hearth.power/v1"),
		entity("child-lock", "hearth.power/v1"), entity("mode", "hearth.enumsetting/v1"),
		entity("fan-level", "hearth.enumsetting/v1"), particles, filter,
	}
	proposal := homekit.Propose(device, entities, homekit.KindAirPurifier)
	assert.Equal(t, []homekit.RoleAssignment{
		{EntityID: "particles", Role: "pm25"}, {EntityID: "filter", Role: "filter_life"},
	}, proposal.Assigned)
	assert.Contains(t, proposal.Unresolved, homekit.UnresolvedRole{
		Role: "active", Reason: "ambiguous", Candidates: []string{"child-lock", "display", "power"},
	})
	assert.Contains(t, proposal.Unresolved, homekit.UnresolvedRole{
		Role: "mode", Reason: "ambiguous", Candidates: []string{"fan-level", "mode"},
	})
	require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindAirPurifier,
		Entities: []homekit.RoleAssignment{{EntityID: "power", Role: "active"}, {EntityID: "fan-level", Role: "speed"}},
	}, inventory(device, entities)))
}

func TestSensorDeviceWithOnlyNumericReadingsExposesSupportedOnes(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "sensor"}
	entities := []homekit.Entity{
		numeric("lux", "illuminance", "lx"), numeric("pressure", "atmospheric_pressure", "hPa"),
		numeric("co2", "carbon_dioxide", "ppm"),
	}
	proposal := homekit.Propose(device, entities, "")
	assert.Empty(t, proposal.Unresolved)
	assert.Equal(t, []homekit.RoleAssignment{
		{EntityID: "lux", Role: "illuminance"}, {EntityID: "co2", Role: "carbon_dioxide"},
	}, proposal.Assigned)
	assert.Equal(t, []string{"pressure"}, proposal.Unmapped)
	require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: proposal.Kind, Entities: proposal.Assigned,
	}, inventory(device, entities)))

	proposal = homekit.Propose(device, entities[1:2], "")
	assert.Equal(t, []homekit.UnresolvedRole{{Reason: "missing_required"}}, proposal.Unresolved,
		"a reading HomeKit cannot show leaves nothing to expose")
}

func TestAirQualitySensorInfersScaledPM25AndAQIButNotPM10(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "sensor"}
	entities := []homekit.Entity{
		scaled("pm25", "particulate_matter", "µg/m³", "epa_pm25_2024"),
		numeric("pm10", "particulate_matter", "µg/m³"),
		scaled("aqi", "air_quality_index", "index", "us_aqi"),
		numeric("voc", "air_quality_index", "index"),
	}
	proposal := homekit.Propose(device, entities, "")
	assert.Empty(t, proposal.Unresolved)
	assert.Equal(t, []homekit.RoleAssignment{{EntityID: "pm25", Role: "pm25"}, {EntityID: "aqi", Role: "aqi"}},
		proposal.Assigned)
	assert.Equal(t, []string{"pm10", "voc"}, proposal.Unmapped,
		"PM1, PM4 and PM10 share metadata, and an unscaled index need not be US AQI")

	explicit := []homekit.RoleAssignment{
		{EntityID: "pm25", Role: "pm25"}, {EntityID: "pm10", Role: "pm10"}, {EntityID: "aqi", Role: "aqi"},
	}
	require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindSensor, Entities: explicit,
	}, inventory(device, entities)))
	var planErr *homekit.PlanError
	require.ErrorAs(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindSensor,
		Entities: []homekit.RoleAssignment{{EntityID: "pm10", Role: "pm25"}},
	}, inventory(device, entities)), &planErr, "PM2.5 needs the EPA PM2.5 scale")
	assert.Equal(t, "entity_type_mismatch", planErr.Reason)
	require.ErrorAs(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindSensor,
		Entities: []homekit.RoleAssignment{{EntityID: "voc", Role: "aqi"}},
	}, inventory(device, entities)), &planErr, "aqi needs the US AQI scale")
	assert.Equal(t, "entity_type_mismatch", planErr.Reason)
}

func TestButtonsComeFromEventSourcesThatSendHomeKitPresses(t *testing.T) {
	t.Parallel()
	events := func(id, names string) homekit.Entity {
		source := entity(id, "hearth.enumevent/v1")
		source.Support = json.RawMessage(`{"state":{},"operations":{},"events":{"names":` + names + `}}`)
		return source
	}
	remote := homekit.Device{ID: "device", Kind: "sensor"}
	action, arrows := events("action", `["single","double","hold","release"]`),
		events("arrows", `["arrow_left_click","arrow_right_click"]`)
	entities := []homekit.Entity{action, arrows, numeric("battery", "battery_level", "%")}
	proposal := homekit.Propose(remote, entities, "")
	assert.Empty(t, proposal.Unresolved)
	assert.Equal(t, []homekit.RoleAssignment{
		{EntityID: "action", Role: "button"}, {EntityID: "battery", Role: "battery"},
	}, proposal.Assigned, "a remote is a sensor Device")
	assert.Equal(t, []string{"arrows"}, proposal.Unmapped)
	var planErr *homekit.PlanError
	require.ErrorAs(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: remote.ID, Kind: homekit.KindSensor,
		Entities: []homekit.RoleAssignment{{EntityID: "arrows", Role: "button"}},
	}, inventory(remote, entities)), &planErr)
	assert.Equal(t, "entity_type_mismatch", planErr.Reason)

	wallSwitch := homekit.Device{ID: "device", Kind: "relay"}
	entities = []homekit.Entity{
		entity("power", "hearth.power/v1"),
		events("scene-1", `["pressed","released","held","pressed_2x"]`),
		events("scene-2", `["pressed","released","held","pressed_2x"]`),
	}
	proposal = homekit.Propose(wallSwitch, entities, "")
	assert.Empty(t, proposal.Unresolved)
	assert.Equal(t, []homekit.RoleAssignment{
		{EntityID: "power", Role: "on"}, {EntityID: "scene-1", Role: "button"}, {EntityID: "scene-2", Role: "button"},
	}, proposal.Assigned)
	require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: wallSwitch.ID, Kind: proposal.Kind, Entities: proposal.Assigned,
	}, inventory(wallSwitch, entities)))
}

func TestEveryAccessoryKindTakesABatteryButNotABatteryAlone(t *testing.T) {
	t.Parallel()
	battery := numeric("battery", "battery_level", "%")
	for _, tc := range []struct {
		deviceKind string
		kind       homekit.AccessoryKind
		primary    homekit.Entity
		role       homekit.Role
	}{
		{"lock", "", entity("lock", "hearth.lock/v1"), "lock"},
		{"sensor", "", entity("temp", "hearth.temperature/v1"), "temperature"},
		{"light", "", entity("power", "hearth.power/v1"), "on"},
		{"cover", "", entity("cover", "hearth.cover/v1"), "position"},
		{"thermostat", "", entity("hvac", "hearth.thermostat/v1"), "thermostat"},
		{"relay", "", entity("power", "hearth.power/v1"), "on"},
		{"relay", homekit.KindOutlet, entity("power", "hearth.power/v1"), "on"},
	} {
		device := homekit.Device{ID: "device", Kind: tc.deviceKind}
		entities := []homekit.Entity{tc.primary, battery}
		proposal := homekit.Propose(device, entities, tc.kind)
		assert.Empty(t, proposal.Unresolved, tc.deviceKind)
		assert.Equal(t, []homekit.RoleAssignment{
			{EntityID: tc.primary.ID, Role: tc.role}, {EntityID: "battery", Role: "battery"},
		}, proposal.Assigned, tc.deviceKind)
		require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
			DeviceID: device.ID, Kind: proposal.Kind, Entities: proposal.Assigned,
		}, inventory(device, entities)), tc.deviceKind)
	}

	device := homekit.Device{ID: "device", Kind: "sensor"}
	proposal := homekit.Propose(device, []homekit.Entity{battery}, "")
	assert.Contains(t, proposal.Unresolved, homekit.UnresolvedRole{Reason: "missing_required"})
	var planErr *homekit.PlanError
	require.ErrorAs(t, homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.KindSensor,
		Entities: []homekit.RoleAssignment{{EntityID: "battery", Role: "battery"}},
	}, inventory(device, []homekit.Entity{battery})), &planErr)
	assert.Equal(t, "roles_unresolved", planErr.Reason)

	second := numeric("battery-2", "battery_level", "%")
	entities := []homekit.Entity{entity("temp", "hearth.temperature/v1"), battery, second}
	proposal = homekit.Propose(device, entities, "")
	assert.Empty(t, proposal.Unresolved, "an ambiguous battery does not block the exposure")
	assert.Equal(t, []homekit.RoleAssignment{{EntityID: "temp", Role: "temperature"}}, proposal.Assigned)
	assert.ElementsMatch(t, []string{"battery", "battery-2"}, proposal.Unmapped)
}

func TestPurifierBatteryIsNeverInferredAsFilterLife(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "air-purifier"}
	battery := numeric("battery", "battery_level", "%")
	entities := []homekit.Entity{entity("power", "hearth.power/v1"), battery}
	proposal := homekit.Propose(device, entities, "")
	assert.Equal(t, []homekit.RoleAssignment{{EntityID: "battery", Role: "battery"}}, proposal.Assigned)
	for _, unresolved := range proposal.Unresolved {
		assert.NotEqual(t, homekit.Role("filter_life"), unresolved.Role)
	}
	for _, role := range []homekit.Role{"battery", "filter_life"} {
		require.NoError(t, homekit.ValidateExposure(homekit.Exposure{
			DeviceID: device.ID, Kind: homekit.KindAirPurifier,
			Entities: []homekit.RoleAssignment{{EntityID: "power", Role: "active"}, {EntityID: "battery", Role: role}},
		}, inventory(device, entities)), "an explicit %s assignment stays valid", role)
	}
}

func TestBinarySensorRequiresClassAndRejectsAnEntityOnAnotherDevice(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "sensor"}
	own := entity("input", "hearth.binarysensor/v1")
	other := entity("other-input", "hearth.binarysensor/v1")
	other.DeviceID = "other-device"
	entities := []homekit.Entity{other, own}
	proposal := homekit.Propose(device, entities, "")
	require.Empty(t, proposal.Assigned)
	require.Len(t, proposal.Unresolved, 1)
	assert.Equal(t, "class_required", proposal.Unresolved[0].Reason)
	assert.Equal(t, []string{"input"}, proposal.Unresolved[0].Candidates)

	exposure := homekit.Exposure{DeviceID: device.ID, Kind: proposal.Kind,
		Entities: []homekit.RoleAssignment{{EntityID: "input", Role: "contact", Inverted: true}},
	}
	inv := inventory(device, entities)
	require.NoError(t, homekit.ValidateExposure(exposure, inv))
	exposure.Entities[0].EntityID = other.ID
	var planErr *homekit.PlanError
	require.ErrorAs(t, homekit.ValidateExposure(exposure, inv), &planErr)
	assert.Equal(t, "entity_not_on_device", planErr.Reason)
}

func TestGarageCoverDoesNotAdvertiseGarageDoorServiceWithoutObstructionEvidence(t *testing.T) {
	t.Parallel()
	device := homekit.Device{ID: "device", Kind: "cover"}
	entities := []homekit.Entity{entity("position", "hearth.cover/v1")}
	proposal := homekit.Propose(device, entities, "")
	require.Equal(t, homekit.KindWindowCovering, proposal.Kind)
	err := homekit.ValidateExposure(homekit.Exposure{
		DeviceID: device.ID, Kind: homekit.AccessoryKind("garage_door"), Entities: proposal.Assigned,
	}, inventory(device, entities))
	var planErr *homekit.PlanError
	require.ErrorAs(t, err, &planErr)
	assert.Equal(t, "kind_incompatible", planErr.Reason)
}

func entity(id, typeID string) homekit.Entity {
	return homekit.Entity{ID: id, DeviceID: "device", Type: typeID}
}

func numeric(id, quantity, unit string) homekit.Entity {
	reading := entity(id, "hearth.numericsensor/v1")
	reading.Support = json.RawMessage(`{"state":{"quantity_kind":"` + quantity + `","unit":"` + unit + `"}}`)
	return reading
}

func scaled(id, quantity, unit, standard string) homekit.Entity {
	reading := entity(id, "hearth.numericsensor/v1")
	reading.Support = json.RawMessage(`{"state":{"quantity_kind":"` + quantity + `","unit":"` + unit +
		`","scale":{"standard":"` + standard + `"}}}`)
	return reading
}

func inventory(device homekit.Device, entities []homekit.Entity) homekit.Inventory {
	result := homekit.Inventory{
		Devices:  map[string]homekit.Device{device.ID: device},
		Entities: make(map[string]homekit.Entity),
	}
	for _, item := range entities {
		result.Entities[item.ID] = item
	}
	return result
}
