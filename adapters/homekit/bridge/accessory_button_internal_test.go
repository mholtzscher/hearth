package homekit

import (
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/service"
)

func buttonEntity(id, names string) Entity {
	return Entity{ID: id, DeviceID: "fixture-switch", Type: "hearth.enumevent/v1", Enabled: true,
		Availability: "available",
		Support:      json.RawMessage(`{"state":{},"operations":{},"events":{"names":` + names + `}}`)}
}

func buildButtons(t *testing.T) (*accessoryBuilder, map[string]Entity) {
	t.Helper()
	power := Entity{ID: "power", DeviceID: "fixture-switch", Type: "hearth.power/v1", Enabled: true,
		Availability: "available", State: &EntityState{Value: json.RawMessage("true")}}
	entities := map[string]Entity{
		"power": power,
		"down":  buttonEntity("down", `["pressed","released","held","pressed_2x","pressed_3x"]`),
		"up":    buttonEntity("up", `["pressed","held","released"]`),
	}
	exposure := Exposure{
		DeviceID: "fixture-switch", Kind: KindSwitch, Name: "Switch", AID: 2,
		Entities: []RoleAssignment{{Role: "on", EntityID: "power"}, {Role: "button", EntityID: "down"},
			{Role: "button", EntityID: "up"}},
		Slots: map[string]uint16{"on/power": 1, "button/up": 2, "button/down": 3},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	return built, entities
}

func TestHAPButtonsAreNumberedInSlotOrderUnderOneServiceLabel(t *testing.T) {
	t.Parallel()
	built, _ := buildButtons(t)
	services := built.accessory.Ss
	require.Len(t, services, 5)
	assert.Equal(t, service.TypeSwitch, services[1].Type)
	assert.True(t, services[1].Primary)
	for i, want := range []struct {
		iid   uint64
		index int
		valid []int
	}{
		{200, 1, []int{0, 2}},
		{300, 2, []int{0, 1, 2}},
	} {
		button := services[i+2]
		require.Equal(t, service.TypeStatelessProgrammableSwitch, button.Type)
		assert.False(t, button.Primary)
		assert.Equal(t, want.iid, button.ID)
		assert.Equal(t, want.index, button.C(characteristic.TypeServiceLabelIndex).Value())
		event := button.C(characteristic.TypeProgrammableSwitchEvent)
		assert.Equal(t, want.iid+47+2, event.ID)
		assert.Equal(t, want.valid, event.ValidVals)
		value, status := event.ValueRequest(nil)
		assert.Zero(t, status)
		assert.Nil(t, value, "HAP reads of a programmable switch event return null")
	}
	label := services[4]
	require.Equal(t, service.TypeServiceLabel, label.Type)
	assert.Equal(t, uint64(serviceLabelSlot)*100, label.ID)
	assert.Equal(t, characteristic.ServiceLabelNamespaceArabicNumerals,
		label.C(characteristic.TypeServiceLabelNamespace).Value())
}

func TestHeldRepeatsBecomeOneLongPressAndRepeatedPressesAllNotify(t *testing.T) {
	t.Parallel()
	built, _ := buildButtons(t)
	start := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	current := start
	r := Runtime{presses: pressFilter{now: func() time.Time { return current }}}
	r.setAccessorsLocked([]*accessoryBuilder{built})
	presses := map[string][]any{}
	for _, button := range built.accessory.Ss[2:4] {
		entity := map[uint64]string{200: "up", 300: "down"}[button.ID]
		button.C(characteristic.TypeProgrammableSwitchEvent).OnCValueUpdate(
			func(_ *characteristic.C, next, _ any, _ *http.Request) {
				presses[entity] = append(presses[entity], next)
			})
	}
	for _, event := range []struct {
		entity, name string
		after        time.Duration
	}{
		{"down", "held", 0},
		{"down", "held", 200 * time.Millisecond},
		{"up", "pressed", 300 * time.Millisecond},
		{"down", "held", 1900 * time.Millisecond}, // still the same hold
		{"down", "released", 2 * time.Second},
		{"down", "held", 2100 * time.Millisecond}, // a new hold
		{"down", "held", 4200 * time.Millisecond}, // no held for 2.1 s: a new hold
		{"up", "pressed", 5 * time.Second},
		{"up", "released", 5 * time.Second},
		{"down", "pressed_3x", 6 * time.Second},
		{"down", "pressed_2x", 7 * time.Second},
	} {
		current = start.Add(event.after)
		r.applyFact(EntityEventFact{EntityID: event.entity, Name: event.name, ReportedAt: current})
	}
	long, single, double := characteristic.ProgrammableSwitchEventLongPress,
		characteristic.ProgrammableSwitchEventSinglePress, characteristic.ProgrammableSwitchEventDoublePress
	assert.Equal(t, []any{long, long, long, double}, presses["down"])
	assert.Equal(t, []any{single, single}, presses["up"], "the same press notifies again")
}

func TestStaleEntityEventsDoNotPress(t *testing.T) {
	t.Parallel()
	built, _ := buildButtons(t)
	now := time.Date(2026, 12, 2, 8, 0, 0, 0, time.UTC)
	r := Runtime{presses: pressFilter{now: func() time.Time { return now }}}
	r.setAccessorsLocked([]*accessoryBuilder{built})
	var presses []any
	built.accessory.Ss[2].C(characteristic.TypeProgrammableSwitchEvent).OnCValueUpdate(
		func(_ *characteristic.C, next, _ any, _ *http.Request) { presses = append(presses, next) })
	r.applyFact(EntityEventFact{EntityID: "up", Name: "pressed", ReportedAt: now.Add(-31 * time.Second)})
	assert.Empty(t, presses, "a press replayed after a Core restart is dropped")
	r.applyFact(EntityEventFact{EntityID: "up", Name: "pressed", ReportedAt: now.Add(-29 * time.Second)})
	assert.Equal(t, []any{characteristic.ProgrammableSwitchEventSinglePress}, presses)
}

func TestHAPButtonReadReportsNoResponseWhenUnreachable(t *testing.T) {
	t.Parallel()
	built, entities := buildButtons(t)
	event := built.accessory.Ss[2].C(characteristic.TypeProgrammableSwitchEvent)
	read := func() int {
		value, status := event.ValueRequest(nil)
		assert.Nil(t, value)
		return status
	}
	assert.Zero(t, read(), "a reachable button reads null")
	up := entities["up"]
	for _, tc := range []struct {
		name   string
		entity Entity
	}{
		{"disabled", Entity{ID: up.ID, Type: up.Type, Enabled: false, Availability: "available"}},
		{"unavailable", Entity{ID: up.ID, Type: up.Type, Enabled: true, Availability: "unavailable"}},
	} {
		entities["up"] = tc.entity
		assert.Equal(t, hapCommunicationFailure, read(), tc.name)
	}
	delete(entities, "up")
	assert.Equal(t, hapCommunicationFailure, read(), "absent")
}

func TestHAPSingleButtonHasNoServiceLabel(t *testing.T) {
	t.Parallel()
	entities := map[string]Entity{"action": buttonEntity("action", `["single","double","hold","release"]`)}
	exposure := Exposure{
		DeviceID: "fixture-switch", Kind: KindSensor, Name: "Remote", AID: 2,
		Entities: []RoleAssignment{{Role: "button", EntityID: "action"}},
		Slots:    map[string]uint16{"button/action": 1},
	}
	built, err := buildAccessory(exposure, Inventory{Entities: entities}, "celsius",
		func(id string) Entity { return entities[id] }, func(uint64, writeIntent) int { return 0 })
	require.NoError(t, err)
	require.Len(t, built.accessory.Ss, 2)
	button := built.accessory.Ss[1]
	assert.Equal(t, service.TypeStatelessProgrammableSwitch, button.Type)
	assert.True(t, button.Primary)
	assert.Nil(t, button.C(characteristic.TypeServiceLabelIndex))
}
