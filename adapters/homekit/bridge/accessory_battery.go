package homekit

import (
	"math"

	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

const lowBatteryPercent = 20

// mapBattery adds a BatteryService for the battery role of any accessory kind.
// Hearth has no charging evidence, so the battery reads as not chargeable.
func mapBattery(b *accessoryBuilder) error {
	battery, exists := assignment(b.exposure, roleBattery)
	if !exists {
		return nil
	}
	s := service.NewBatteryService()
	b.bind(s.BatteryLevel.C, battery.EntityID, func(e Entity) (any, bool) { return batteryPercent(e) }, nil)
	b.bind(s.StatusLowBattery.C, battery.EntityID, func(e Entity) (any, bool) {
		level, ok := batteryPercent(e)
		if level < lowBatteryPercent {
			return characteristic.StatusLowBatteryBatteryLevelLow, ok
		}
		return characteristic.StatusLowBatteryBatteryLevelNormal, ok
	}, nil)
	b.bind(s.ChargingState.C, battery.EntityID, func(Entity) (any, bool) {
		return characteristic.ChargingStateNotChargeable, true
	}, nil)
	return b.addService(slot(battery), s.S, false)
}

// batteryPercent is the whole percentage HomeKit shows, so the low-battery
// status agrees with the displayed level.
func batteryPercent(e Entity) (int, bool) {
	v, ok := stateValue[float64](e)
	if !ok || math.IsNaN(v) {
		return 0, false
	}
	return int(math.Round(min(max(v, 0), maxPercent))), true
}
