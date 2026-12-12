// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCurrentAmbientLightLevel = "6B"

type CurrentAmbientLightLevel struct {
	*Float
}

func NewCurrentAmbientLightLevel() *CurrentAmbientLightLevel {
	const minimum = 0.0001
	const maximum = 100000

	c := NewFloat(TypeCurrentAmbientLightLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(minimum)
	c.SetMaxValue(maximum)

	c.SetValue(minimum)
	c.Unit = UnitLux

	return &CurrentAmbientLightLevel{c}
}
