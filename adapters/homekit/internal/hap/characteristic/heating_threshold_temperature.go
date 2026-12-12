// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeHeatingThresholdTemperature = "12"

type HeatingThresholdTemperature struct {
	*Float
}

func NewHeatingThresholdTemperature() *HeatingThresholdTemperature {
	const maximum = 25

	c := NewFloat(TypeHeatingThresholdTemperature)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)
	c.SetStepValue(temperatureStep)
	c.SetValue(0)
	c.Unit = UnitCelsius

	return &HeatingThresholdTemperature{c}
}
