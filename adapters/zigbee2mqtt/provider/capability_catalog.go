package zigbee2mqtt

import "github.com/mholtzscher/hearth/sdk/entitytypes/quantitykind"

// numericSensorMapping maps one exact Zigbee2MQTT numeric expose to a
// read-only Hearth Entity. Upstream units must match exactly; an empty unit
// is not a wildcard. The family planner decides root selection and bounds:
// ambient sensors use these fixed bounds, electrical sensors prefer valid
// upstream bounds and use these bounds only when both are absent.
//
// This is capability data, not a device-model catalog or a planning language.
// Familiar exposes on another model need no entry. New conversion or family
// behavior belongs in Go, not in flags or expressions on these records.
type numericSensorMapping struct {
	exposeName   string
	key          string
	displayName  string
	upstreamUnit string
	unit         string
	quantityKind string
	minimum      float64
	maximum      float64
}

// ambientNumericSensors preserves capability order, then inventory order
// within each capability. Temperature has a different contract and is
// planned separately before these read-only numeric sensors.
//
//nolint:mnd // Literal catalog bounds are capability data, not algorithmic constants.
func ambientNumericSensors() []numericSensorMapping {
	return []numericSensorMapping{
		{
			exposeName:   "humidity",
			key:          "humidity",
			displayName:  "Humidity",
			quantityKind: quantitykind.RelativeHumidity,
			upstreamUnit: "%",
			unit:         "%",
			minimum:      0,
			maximum:      100,
		},
		{
			// The Third Reality 3RSNL02043Z night light reports a root
			// illuminance expose in lux. The envelope is a validation bound,
			// not a claimed operating range.
			exposeName:   "illuminance",
			key:          "illuminance",
			displayName:  "Illuminance",
			quantityKind: quantitykind.Illuminance,
			upstreamUnit: "lx",
			unit:         "lx",
			minimum:      0,
			maximum:      1e9,
		},
		{
			exposeName: "battery", key: "battery", displayName: "Battery", quantityKind: quantitykind.BatteryLevel,
			upstreamUnit: "%", unit: "%", minimum: 0, maximum: 100,
		},
	}
}

// smartPlugElectricalSensors preserves relay attribute order. The bounds
// are conservative validation envelopes, not claimed operating ranges.
// Numeric power deliberately has a different key from boolean relay power.
//
//nolint:mnd // Keep each fallback validation envelope beside its exact capability mapping.
func smartPlugElectricalSensors() []numericSensorMapping {
	return []numericSensorMapping{
		{
			exposeName:   "ac_frequency",
			key:          "acfrequency",
			displayName:  "AC Frequency",
			quantityKind: quantitykind.Frequency,
			upstreamUnit: "Hz",
			unit:         "Hz",
			minimum:      0,
			maximum:      1000,
		},
		{
			exposeName:   "power",
			key:          "electricalpower",
			displayName:  "Electrical Power",
			quantityKind: quantitykind.ElectricalPower,
			upstreamUnit: "W",
			unit:         "W",
			minimum:      0,
			maximum:      1e9,
		},
		{
			exposeName:   "power_factor",
			key:          "powerfactor",
			displayName:  "Power Factor",
			quantityKind: quantitykind.PowerFactor,
			upstreamUnit: "",
			unit:         "ratio",
			minimum:      0,
			maximum:      1,
		},
		{
			exposeName: "energy", key: "energy", displayName: "Energy", quantityKind: quantitykind.Energy,
			upstreamUnit: "kWh", unit: "kWh", minimum: 0, maximum: 1e15,
		},
		{
			exposeName: "current", key: "current", displayName: "Current", quantityKind: quantitykind.ElectricCurrent,
			upstreamUnit: "A", unit: "A", minimum: 0, maximum: 1e6,
		},
		{
			exposeName: "voltage", key: "voltage", displayName: "Voltage", quantityKind: quantitykind.Voltage,
			upstreamUnit: "V", unit: "V", minimum: 0, maximum: 1e6,
		},
	}
}

// binarySensorMapping maps one exact Zigbee2MQTT binary expose to a
// read-only Hearth Entity. The record carries capability identity only: the
// root's Device-unique State property, endpoint, and declared value_on/
// value_off all come from inventory. Hearth true means value_on.
//
// This is capability data, not a device-model catalog or a planning language.
type binarySensorMapping struct {
	exposeName  string
	key         string
	displayName string
}

// binarySensorMappings preserves read-only binary capability order. These
// records follow the numeric sensor records so the 3RSNL02043Z night light
// keeps illuminance before occupancy.
func binarySensorMappings() []binarySensorMapping {
	return []binarySensorMapping{
		{exposeName: "occupancy", key: "occupancy", displayName: "Occupancy"},
		// Captured contacts declare value_on false, so Hearth true means open.
		{exposeName: "contact", key: "contact", displayName: "Contact Open"},
		{exposeName: "water_leak", key: "waterleak", displayName: "Water Leak"},
		{exposeName: "vibration", key: "vibration", displayName: "Vibration"},
		{exposeName: "battery_low", key: "batterylow", displayName: "Battery Low"},
		{exposeName: "tamper", key: "tamper", displayName: "Tamper"},
	}
}

// numericSettingMapping identifies one observable setting. An empty
// expectedUnit requires an empty upstream unit and omits the Hearth unit.
type numericSettingMapping struct {
	exposeName   string
	key          string
	displayName  string
	expectedUnit string
	quantityKind string
}

// smartPlugNumericSettings preserves relay setting order. All settings use
// discovered bounds and require publish, set, and get access.
func smartPlugNumericSettings() []numericSettingMapping {
	return []numericSettingMapping{
		{
			exposeName: "led_brightness", key: "ledbrightness", displayName: "LED Brightness",
			quantityKind: quantitykind.Brightness, expectedUnit: "%",
		},
		{
			exposeName: "countdown_to_turn_off", key: "countdowntoturnoff",
			displayName: "Countdown To Turn Off", quantityKind: quantitykind.Duration, expectedUnit: "s",
		},
		{
			exposeName: "countdown_to_turn_on", key: "countdowntoturnon",
			displayName: "Countdown To Turn On", quantityKind: quantitykind.Duration, expectedUnit: "s",
		},
	}
}

type enumActionMapping struct {
	exposeName  string
	key         string
	displayName string
}

// lightEnumActions preserves planner order regardless of expose order.
func lightEnumActions() []enumActionMapping {
	return []enumActionMapping{
		{exposeName: "effect", key: "effect", displayName: "Effect"},
		{exposeName: "gradient_scene", key: "gradientscene", displayName: "Gradient Scene"},
	}
}
