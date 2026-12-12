// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCoolingThresholdTemperature = "D"

type CoolingThresholdTemperature struct {
	*Float
}

func NewCoolingThresholdTemperature() *CoolingThresholdTemperature {
	const minimum = 10
	const maximum = 35

	c := NewFloat(TypeCoolingThresholdTemperature)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(minimum)
	c.SetMaxValue(maximum)
	c.SetStepValue(temperatureStep)
	c.SetValue(minimum)
	c.Unit = UnitCelsius

	return &CoolingThresholdTemperature{c}
}
