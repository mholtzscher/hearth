// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeTargetTemperature = "35"

type TargetTemperature struct {
	*Float
}

func NewTargetTemperature() *TargetTemperature {
	const minimum = 10
	const maximum = 38

	c := NewFloat(TypeTargetTemperature)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(minimum)
	c.SetMaxValue(maximum)
	c.SetStepValue(temperatureStep)
	c.SetValue(minimum)
	c.Unit = UnitCelsius

	return &TargetTemperature{c}
}
