// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeColorTemperature = "CE"

type ColorTemperature struct {
	*Int
}

func NewColorTemperature() *ColorTemperature {
	const minimum = 140
	const maximum = 500

	c := NewInt(TypeColorTemperature)
	c.Format = FormatUInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(minimum)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.mustSetInitialValue(minimum)

	return &ColorTemperature{c}
}
