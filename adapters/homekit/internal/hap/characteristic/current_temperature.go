// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCurrentTemperature = "11"

type CurrentTemperature struct {
	*Float
}

func NewCurrentTemperature() *CurrentTemperature {
	const maximum = 100

	c := NewFloat(TypeCurrentTemperature)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)
	c.SetStepValue(temperatureStep)
	c.SetValue(0)
	c.Unit = UnitCelsius

	return &CurrentTemperature{c}
}
