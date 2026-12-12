package homekit

import (
	"context"
	"encoding/json"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
	"testing/synctest"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

func TestHAPWriteUsesCanonicalStateAndReturnsLocalRejections(t *testing.T) {
	t.Parallel()
	const id = "ent_01900000-0000-7000-8000-000000000001"
	entity := Entity{ID: id, DeviceID: "dev_01900000-0000-7000-8000-000000000001", Type: "hearth.power/v1",
		Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("true")},
		Support: json.RawMessage(`{"state":{},"operations":{"set":{}}}`)}
	exposure := Exposure{
		DeviceID: entity.DeviceID, Kind: KindLightbulb, Name: "Test light", AID: 2,
		Entities: []RoleAssignment{{Role: "on", EntityID: id}}, Slots: map[string]uint16{"on/" + id: 1},
	}
	var writes []writeIntent
	b, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
		func(string) Entity { return entity }, func(_ uint64, intent writeIntent) int {
			writes = append(writes, intent)
			return 0
		})
	require.NoError(t, err)
	require.Len(t, b.accessory.Ss, 2)
	require.Equal(t, service.TypeLightbulb, b.accessory.Ss[1].Type)
	on := b.accessory.Ss[1].C(characteristic.TypeOn)
	require.NotNil(t, on)
	request := httptest.NewRequest(http.MethodPut, "/characteristics", http.NoBody)
	_, status := on.SetValueRequest(true, request)
	assert.Zero(t, status)
	_, status = on.SetValueRequest(false, request)
	assert.Zero(t, status)
	require.Len(t, writes, 2, "same-value writes are distinct requests")
	assert.Equal(t, map[string]any{"value": false}, writes[1].Parameters)
	value, status := on.ValueRequest(request)
	assert.Zero(t, status)
	assert.Equal(t, true, value, "admission does not replace observed State")
	assert.Equal(t, true, on.Value(), "no requested value is published to event subscribers")
	_, status = on.SetValueRequest("false", request)
	assert.Equal(t, hapInvalidValue, status)
	entity.Availability = "unavailable"
	_, status = on.SetValueRequest(false, request)
	assert.Equal(t, hapCommunicationFailure, status)
	_, status = on.ValueRequest(request)
	assert.Equal(t, hapCommunicationFailure, status)
	assert.Len(t, writes, 2)
}

func TestHAPRGBLightReadsAndWritesHueAndSaturation(t *testing.T) {
	t.Parallel()
	power := Entity{ID: "power", DeviceID: "light", Type: "hearth.power/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("true")},
		Support: json.RawMessage(`{"state":{},"operations":{"set":{}}}`)}
	color := Entity{
		ID:           "color",
		DeviceID:     "light",
		Type:         "hearth.colorrgb/v1",
		Enabled:      true,
		Availability: "available",
		State:        &EntityState{Value: json.RawMessage(`{"active":true,"red":0,"green":0,"blue":255}`)},
		Support:      json.RawMessage(`{"state":{},"operations":{"set":{}}}`),
	}
	entities := map[string]Entity{"power": power, "color": color}
	exposure := Exposure{
		DeviceID: "light", Kind: KindLightbulb, Name: "Light", AID: 2,
		Entities: []RoleAssignment{{Role: "on", EntityID: "power"}, {Role: "color", EntityID: "color"}},
		Slots:    map[string]uint16{"on/power": 1, "color/color": 2},
	}
	var writes []writeIntent
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(_ uint64, intent writeIntent) int {
			writes = append(writes, intent)
			return 0
		})
	require.NoError(t, err)
	light := built.accessory.Ss[1]
	request := httptest.NewRequest(http.MethodPut, "/characteristics", http.NoBody)
	assertHAPValue(t, light.C(characteristic.TypeHue), request, 240.0)
	assertHAPValue(t, light.C(characteristic.TypeSaturation), request, 100.0)
	_, status := light.C(characteristic.TypeHue).SetValueRequest(float64(120), request)
	require.Zero(t, status)
	require.Len(t, writes, 1)
	write := writes[0]
	assert.Equal(t, []string{"color", "set", groupHSV, "hue"},
		[]string{write.EntityID, write.Operation, write.Group, write.Field})
	assert.Equal(t, map[string]any{"hue": int64(120)}, write.Parameters, "the runner converts the batch to RGB")
}

func TestHAPCoverTargetRollsBackToObservedPositionOnCoreTimeout(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const id = "ent_01900000-0000-7000-8000-000000000001"
		entity := Entity{ID: id, DeviceID: "dev_01900000-0000-7000-8000-000000000001", Type: "hearth.cover/v1",
			Enabled: true, Availability: "available",
			State:   &EntityState{Value: json.RawMessage(`{"position":15,"motion":"opening"}`)},
			Support: json.RawMessage(`{"state":{},"operations":{"set":{},"stop":{}}}`)}
		exposure := Exposure{
			DeviceID: entity.DeviceID, Kind: KindWindowCovering, Name: "Cover", AID: 2,
			Entities: []RoleAssignment{{Role: "position", EntityID: id}}, Slots: map[string]uint16{"position/" + id: 1},
		}
		commands := make(chan executedWrite)
		release := make(chan struct{})
		core := heldTimeoutExecutor{commands: commands, release: release}
		lookup := func(string) Entity { return entity }
		runner := newCommandRunner(t.Context(), core, lookup, slog.New(slog.DiscardHandler))
		defer runner.close()
		built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
			lookup, runner.submit)
		require.NoError(t, err)
		cover := built.accessory.Ss[1]
		require.Equal(t, service.TypeWindowCovering, cover.Type)
		target := cover.C(characteristic.TypeTargetPosition)
		current := cover.C(characteristic.TypeCurrentPosition)
		motion := cover.C(characteristic.TypePositionState)
		events := make(chan any, 3)
		target.OnCValueUpdate(func(_ *characteristic.C, next, _ any, _ *http.Request) { events <- next })
		request := httptest.NewRequest(http.MethodPut, "/characteristics", http.NoBody)
		_, status := target.SetValueRequest(float64(70), request)
		require.Zero(t, status)
		command := <-commands
		assert.Equal(t, executedWrite{id, "set", map[string]any{"position": int64(70)}}, command)
		assertHAPValue(t, current, request, 15)
		assertHAPValue(t, motion, request, characteristic.PositionStateIncreasing)
		assertHAPValue(t, target, request, float64(70))
		entity.State = &EntityState{Value: json.RawMessage(`{"position":30,"motion":"opening"}`)}
		for _, binding := range built.bindings {
			binding.update(entity)
		}
		assertHAPValue(t, current, request, 30)
		assertHAPValue(t, target, request, float64(70))
		assert.Empty(t, events, "an intermediate Observation must not publish a different target")
		close(release)
		synctest.Wait()
		assertHAPValue(t, target, request, 30)
		require.Len(t, events, 1)
		assert.Equal(t, 30, <-events)
	})
}

func TestHAPCoverStopDoesNotWaitForMoveOutcome(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		const id = "cover-position"
		entity := Entity{ID: id, DeviceID: "cover", Type: "hearth.cover/v1",
			Enabled: true, Availability: "available",
			State:   &EntityState{Value: json.RawMessage(`{"position":15,"motion":"opening"}`)},
			Support: json.RawMessage(`{"state":{},"operations":{"set":{},"stop":{}}}`)}
		exposure := Exposure{
			DeviceID: entity.DeviceID, Kind: KindWindowCovering, Name: "Cover", AID: 2,
			Entities: []RoleAssignment{{Role: "position", EntityID: id}}, Slots: map[string]uint16{"position/" + id: 1},
		}
		executor := movingCoverExecutor{calls: make(chan executedWrite, 2)}
		lookup := func(string) Entity { return entity }
		runner := newCommandRunner(t.Context(), executor, lookup, slog.New(slog.DiscardHandler))
		defer runner.close()
		built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
			lookup, runner.submit)
		require.NoError(t, err)
		cover := built.accessory.Ss[1]
		req := httptest.NewRequest(http.MethodPut, "/characteristics", http.NoBody)
		_, status := cover.C(characteristic.TypeTargetPosition).SetValueRequest(float64(70), req)
		require.Zero(t, status)
		synctest.Wait()
		require.Len(t, executor.calls, 1)
		assert.Equal(t, "set", (<-executor.calls).operation)
		_, status = cover.C(characteristic.TypeHoldPosition).SetValueRequest(true, req)
		require.Zero(t, status)
		synctest.Wait()
		require.Len(t, executor.calls, 1)
		assert.Equal(t, executedWrite{id, "stop", map[string]any{}}, <-executor.calls)
	})
}

type movingCoverExecutor struct{ calls chan executedWrite }

func (e movingCoverExecutor) ExecuteCommand(ctx context.Context, id, operation string, parameters any) error {
	e.calls <- executedWrite{id, operation, parameters}
	if operation == "set" {
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func TestHAPPurifierWithOnlyActiveRoleHasReadableNonWritableMode(t *testing.T) {
	t.Parallel()
	const id = "fixture-power"
	entity := Entity{ID: id, DeviceID: "fixture-purifier", Type: "hearth.power/v1",
		Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("true")}}
	exposure := Exposure{
		DeviceID: entity.DeviceID, Kind: KindAirPurifier, Name: "Purifier", AID: 2,
		Entities: []RoleAssignment{{Role: "active", EntityID: id}}, Slots: map[string]uint16{"active/" + id: 1},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
		func(string) Entity { return entity }, func(uint64, writeIntent) int {
			t.Fatal("unmapped purifier mode must not issue a Command")
			return 0
		})
	require.NoError(t, err)
	mode := built.accessory.Ss[1].C(characteristic.TypeTargetAirPurifierState)
	require.NotNil(t, mode)
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, mode, read, characteristic.TargetAirPurifierStateManual)
	assert.False(t, mode.IsWritable())
	entity.Availability = "unavailable"
	_, status := mode.ValueRequest(read)
	assert.Equal(t, hapCommunicationFailure, status)
}

type heldTimeoutExecutor struct {
	commands chan executedWrite
	release  chan struct{}
}

func (exec heldTimeoutExecutor) ExecuteCommand(ctx context.Context, id, operation string, parameters any) error {
	select {
	case exec.commands <- executedWrite{id, operation, parameters}:
	case <-ctx.Done():
		return ctx.Err()
	}
	select {
	case <-exec.release:
		return &CommandError{HTTPStatus: http.StatusGatewayTimeout}
	case <-ctx.Done():
		return ctx.Err()
	}
}

func assertHAPValue(t *testing.T, c *characteristic.C, request *http.Request, expected any) {
	t.Helper()
	value, status := c.ValueRequest(request)
	require.Zero(t, status)
	assert.Equal(t, expected, value)
}

// Paired controllers keep characteristic IIDs, so new types only append.
func TestCharacteristicIIDOffsetsAreAppendOnly(t *testing.T) {
	t.Parallel()
	for typeID, offset := range map[string]int{
		characteristic.TypeOn:                       6,
		characteristic.TypeLeakDetected:             39,
		characteristic.TypeCurrentAmbientLightLevel: 40,
		characteristic.TypeBatteryLevel:             41,
		characteristic.TypeChargingState:            42,
		characteristic.TypeStatusLowBattery:         43,
		characteristic.TypeCarbonDioxideDetected:    44,
		characteristic.TypeCarbonDioxideLevel:       45,
		characteristic.TypePM10Density:              46,
		characteristic.TypeProgrammableSwitchEvent:  47,
		characteristic.TypeServiceLabelIndex:        48,
		characteristic.TypeServiceLabelNamespace:    49,
	} {
		assert.Equal(t, offset, slices.Index(characteristicIDs(), typeID), typeID)
	}
}

func TestHAPLightSensorClampsLuxAndNotifiesChanges(t *testing.T) {
	t.Parallel()
	const id = "fixture-lux"
	entity := Entity{ID: id, DeviceID: "fixture-sensor", Type: "hearth.numericsensor/v1",
		Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("0")}}
	exposure := Exposure{
		DeviceID: entity.DeviceID,
		Kind:     KindSensor,
		Name:     "Sensor",
		AID:      2,
		Entities: []RoleAssignment{
			{Role: "illuminance", EntityID: id},
		},
		Slots: map[string]uint16{"illuminance/" + id: 3},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
		func(string) Entity { return entity }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	sensor := built.accessory.Ss[1]
	require.Equal(t, service.TypeLightSensor, sensor.Type)
	level := sensor.C(characteristic.TypeCurrentAmbientLightLevel)
	assert.Equal(t, uint64(300+40+2), level.Id, "slot 3 at the appended offset")
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, level, read, 0.0001)
	events := make(chan any, 1)
	level.OnCValueUpdate(func(_ *characteristic.C, next, _ any, _ *http.Request) { events <- next })
	entity.State = &EntityState{Value: json.RawMessage("250000")}
	for _, binding := range built.bindings {
		binding.update(entity)
	}
	require.Len(t, events, 1)
	assert.InDelta(t, 100000.0, <-events, 0)
	assertHAPValue(t, level, read, 100000.0)
}

func TestHAPCarbonDioxideSensorIsAbnormalFromOneThousandPPM(t *testing.T) {
	t.Parallel()
	const id = "fixture-co2"
	entity := Entity{ID: id, DeviceID: "fixture-sensor", Type: "hearth.numericsensor/v1",
		Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("999.5")}}
	exposure := Exposure{
		DeviceID: entity.DeviceID, Kind: KindSensor, Name: "Sensor", AID: 2,
		Entities: []RoleAssignment{{Role: "carbon_dioxide", EntityID: id}},
		Slots:    map[string]uint16{"carbon_dioxide/" + id: 1},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
		func(string) Entity { return entity }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	sensor := built.accessory.Ss[1]
	require.Equal(t, service.TypeCarbonDioxideSensor, sensor.Type)
	detected := sensor.C(characteristic.TypeCarbonDioxideDetected)
	level := sensor.C(characteristic.TypeCarbonDioxideLevel)
	assert.Equal(t, uint64(100+44+2), detected.Id)
	assert.Equal(t, uint64(100+45+2), level.Id)
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, detected, read, characteristic.CarbonDioxideDetectedCO2LevelsNormal)
	assertHAPValue(t, level, read, 999.5)
	events := make(chan any, 1)
	detected.OnCValueUpdate(func(_ *characteristic.C, next, _ any, _ *http.Request) { events <- next })
	entity.State = &EntityState{Value: json.RawMessage("1000")}
	for _, binding := range built.bindings {
		binding.update(entity)
	}
	require.Len(t, events, 1)
	assert.Equal(t, characteristic.CarbonDioxideDetectedCO2LevelsAbnormal, <-events)
	assertHAPValue(t, level, read, 1000.0)
	for _, tc := range []struct {
		reading  string
		level    float64
		detected int
	}{
		{"250000", 100000, characteristic.CarbonDioxideDetectedCO2LevelsAbnormal},
		{"-5", 0, characteristic.CarbonDioxideDetectedCO2LevelsNormal},
	} {
		entity.State = &EntityState{Value: json.RawMessage(tc.reading)}
		assertHAPValue(t, level, read, tc.level)
		assertHAPValue(t, detected, read, tc.detected)
	}
}

func TestHAPAirQualitySensorCombinesRolesAndFollowsAQI(t *testing.T) {
	t.Parallel()
	reading := func(id, value string) Entity {
		return Entity{ID: id, DeviceID: "fixture-sensor", Type: "hearth.numericsensor/v1", Enabled: true,
			Availability: "available", State: &EntityState{Value: json.RawMessage(value)}}
	}
	entities := map[string]Entity{"pm25": reading("pm25", "40"), "pm10": reading("pm10", "60"),
		"aqi": reading("aqi", "30")}
	exposure := Exposure{
		DeviceID: "fixture-sensor", Kind: KindSensor, Name: "Sensor", AID: 2,
		Entities: []RoleAssignment{
			{Role: "pm25", EntityID: "pm25"}, {Role: "pm10", EntityID: "pm10"}, {Role: "aqi", EntityID: "aqi"},
		},
		Slots: map[string]uint16{"pm25/pm25": 2, "pm10/pm10": 3, "aqi/aqi": 4},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	require.Len(t, built.accessory.Ss, 2, "one service for every air quality role")
	sensor := built.accessory.Ss[1]
	require.Equal(t, service.TypeAirQualitySensor, sensor.Type)
	assert.True(t, sensor.Primary)
	assert.Equal(t, uint64(200), sensor.Id, "the earliest slot")
	quality := sensor.C(characteristic.TypeAirQuality)
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, quality, read, characteristic.AirQualityExcellent)
	assertHAPValue(t, sensor.C(characteristic.TypePM2_5Density), read, 40.0)
	pm10 := sensor.C(characteristic.TypePM10Density)
	assert.Equal(t, uint64(200+46+2), pm10.Id)
	assertHAPValue(t, pm10, read, 60.0)
	events := make(chan any, 1)
	quality.OnCValueUpdate(func(_ *characteristic.C, next, _ any, _ *http.Request) { events <- next })
	entities["aqi"] = reading("aqi", "160")
	for _, binding := range built.bindings {
		binding.update(entities[binding.entity])
	}
	require.Len(t, events, 1)
	assert.Equal(t, characteristic.AirQualityInferior, <-events)

	exposure.Entities = exposure.Entities[:2]
	built, err = buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	assertHAPValue(t, built.accessory.Ss[1].C(characteristic.TypeAirQuality), read, characteristic.AirQualityFair)
}

func TestHAPUnscaledIndexLeavesAirQualityToPM25(t *testing.T) {
	t.Parallel()
	device := Device{ID: "fixture-sensor", Kind: "sensor"}
	pm25 := Entity{ID: "pm25", DeviceID: device.ID, Type: "hearth.numericsensor/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("40")},
		Support: json.RawMessage(`{"state":{"quantity_kind":"particulate_matter","unit":"µg/m³",
			"scale":{"standard":"epa_pm25_2024"}}}`)}
	voc := Entity{ID: "voc", DeviceID: device.ID, Type: "hearth.numericsensor/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("10")},
		Support: json.RawMessage(`{"state":{"quantity_kind":"air_quality_index","unit":"index"}}`)}
	entities := map[string]Entity{"pm25": pm25, "voc": voc}
	proposal := Propose(device, []Entity{pm25, voc}, "")
	exposure := Exposure{DeviceID: device.ID, Kind: proposal.Kind, AID: 2, Entities: proposal.Assigned,
		Slots: map[string]uint16{"pm25/pm25": 1}}
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, built.accessory.Ss[1].C(characteristic.TypeAirQuality), read, characteristic.AirQualityFair)
}

func TestHAPPM10OnlyAirQualityIsUnknown(t *testing.T) {
	t.Parallel()
	pm10 := Entity{ID: "pm10", DeviceID: "fixture-sensor", Type: "hearth.numericsensor/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("60")}}
	exposure := Exposure{DeviceID: "fixture-sensor", Kind: KindSensor, AID: 2,
		Entities: []RoleAssignment{{Role: "pm10", EntityID: "pm10"}}, Slots: map[string]uint16{"pm10/pm10": 1}}
	built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{"pm10": pm10}}, "celsius",
		func(string) Entity { return pm10 }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	sensor := built.accessory.Ss[1]
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, sensor.C(characteristic.TypeAirQuality), read, characteristic.AirQualityUnknown)
	assertHAPValue(t, sensor.C(characteristic.TypePM10Density), read, 60.0)
	assert.Nil(t, sensor.C(characteristic.TypePM2_5Density))
}

func TestHAPBatteryServiceReportsLevelAndLowBatteryBelowTwentyPercent(t *testing.T) {
	t.Parallel()
	const lockID, batteryID = "fixture-lock", "fixture-battery"
	lock := Entity{ID: lockID, DeviceID: "fixture-device", Type: "hearth.lock/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage(`"locked"`)}}
	battery := Entity{ID: batteryID, DeviceID: "fixture-device", Type: "hearth.numericsensor/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("19.4")}}
	entities := map[string]Entity{lockID: lock, batteryID: battery}
	exposure := Exposure{
		DeviceID: "fixture-device", Kind: KindLock, Name: "Lock", AID: 2,
		Entities: []RoleAssignment{{Role: "lock", EntityID: lockID}, {Role: "battery", EntityID: batteryID}},
		Slots:    map[string]uint16{"lock/" + lockID: 1, "battery/" + batteryID: 2},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	require.Len(t, built.accessory.Ss, 3)
	batteryService := built.accessory.Ss[2]
	require.Equal(t, service.TypeBatteryService, batteryService.Type)
	assert.False(t, batteryService.Primary)
	level := batteryService.C(characteristic.TypeBatteryLevel)
	low := batteryService.C(characteristic.TypeStatusLowBattery)
	assert.Equal(t, uint64(200+41+2), level.Id)
	read := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	assertHAPValue(t, level, read, 19)
	assertHAPValue(t, low, read, characteristic.StatusLowBatteryBatteryLevelLow)
	assertHAPValue(t, batteryService.C(characteristic.TypeChargingState), read,
		characteristic.ChargingStateNotChargeable)
	events := make(chan any, 1)
	low.OnCValueUpdate(func(_ *characteristic.C, next, _ any, _ *http.Request) { events <- next })
	battery.State = &EntityState{Value: json.RawMessage("80")}
	entities[batteryID] = battery
	for _, binding := range built.bindings {
		binding.update(entities[binding.entity])
	}
	require.Len(t, events, 1)
	assert.Equal(t, characteristic.StatusLowBatteryBatteryLevelNormal, <-events)
	assertHAPValue(t, level, read, 80)
	entities[batteryID] = Entity{ID: batteryID, DeviceID: "fixture-device", Type: "hearth.numericsensor/v1",
		Enabled: true, Availability: "available", State: &EntityState{Value: json.RawMessage("19.5")}}
	assertHAPValue(t, level, read, 20)
	assertHAPValue(t, low, read, characteristic.StatusLowBatteryBatteryLevelNormal)
}

func TestHAPLockCurrentAndTargetStayDistinct(t *testing.T) {
	t.Parallel()
	const id = "ent_01900000-0000-7000-8000-000000000001"
	entity := Entity{ID: id, DeviceID: "dev_01900000-0000-7000-8000-000000000001", Type: "hearth.lock/v1",
		Enabled: true, Availability: "available", State: &EntityState{},
		Support: json.RawMessage(`{"state":{},"operations":{"set":{}}}`)}
	exposure := Exposure{
		DeviceID: entity.DeviceID, Kind: KindLock, Name: "Lock", AID: 2,
		Entities: []RoleAssignment{{Role: "lock", EntityID: id}}, Slots: map[string]uint16{"lock/" + id: 1},
	}
	entity.State.Value = json.RawMessage(`"unlocked"`)
	built, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "celsius",
		func(string) Entity { return entity },
		func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	lock := built.accessory.Ss[1]
	request := httptest.NewRequest(http.MethodGet, "/characteristics", http.NoBody)
	current, target := lock.C(characteristic.TypeLockCurrentState), lock.C(characteristic.TypeLockTargetState)
	for _, row := range []struct {
		state           string
		current, target int
	}{
		{`"unlocked"`, 0, 0}, {`"locking"`, 0, 1}, {`"locked"`, 1, 1}, {`"jammed"`, 2, 1}, {`"unknown"`, 3, 1},
	} {
		entity.State.Value = json.RawMessage(row.state)
		assertHAPValue(t, current, request, row.current)
		assertHAPValue(t, target, request, row.target)
	}
	assert.True(t, target.RequiresTimedWrite())
}

func TestHAPThermostatSelectsOnlySupportedModesAndUsesCelsius(t *testing.T) {
	t.Parallel()
	const id = "fixture-thermostat"
	entity := Entity{ID: id, DeviceID: "fixture-device", Type: "hearth.thermostat/v1",
		Enabled: true, Availability: "available",
		State: &EntityState{Value: json.RawMessage(`{"mode":"heat","activity":"heating",
			"current_temperature":21500,"target_temperature":22000}`)},
		Support: json.RawMessage(`{"state":{"modes":["off","heat","heat_cool","auto"],"temperature_minimum":16000,
			"temperature_maximum":32000},"operations":{"set_mode":{},"set_target":{}}}`)}
	exposure := Exposure{
		DeviceID: entity.DeviceID, Kind: KindThermostat, Name: "Thermostat", AID: 2,
		Entities: []RoleAssignment{{Role: "thermostat", EntityID: id}}, Slots: map[string]uint16{"thermostat/" + id: 1},
	}
	var writes []writeIntent
	b, err := buildAccessory(exposure, Inventory{Entities: map[string]Entity{id: entity}}, "fahrenheit",
		func(string) Entity { return entity }, func(_ uint64, intent writeIntent) int {
			writes = append(writes, intent)
			return 0
		})
	require.NoError(t, err)
	thermostat := b.accessory.Ss[1]
	req := httptest.NewRequest(http.MethodPut, "/characteristics", http.NoBody)
	assertHAPValue(t, thermostat.C(characteristic.TypeCurrentTemperature), req, 21.5)
	assertHAPValue(t, thermostat.C(characteristic.TypeTemperatureDisplayUnits), req, 1)
	assert.Nil(t, thermostat.C(characteristic.TypeCurrentRelativeHumidity), "no humidity evidence")
	mode := thermostat.C(characteristic.TypeTargetHeatingCoolingState)
	assert.Equal(t, []int{0, 1, 3}, mode.ValidVals)
	_, status := mode.SetValueRequest(float64(2), req)
	assert.Equal(t, hapInvalidValue, status)
	_, status = mode.SetValueRequest(float64(3), req)
	assert.Zero(t, status)
	_, status = thermostat.C(characteristic.TypeTargetTemperature).SetValueRequest(21.5, req)
	assert.Zero(t, status)
	require.Len(t, writes, 2)
	assert.Equal(t, "set_mode", writes[0].Operation)
	assert.Equal(t, map[string]any{"mode": "heat_cool"}, writes[0].Parameters)
	assert.Equal(t, "set_target", writes[1].Operation)
	assert.Equal(t, map[string]any{"temperature": int64(21500)}, writes[1].Parameters)
}
