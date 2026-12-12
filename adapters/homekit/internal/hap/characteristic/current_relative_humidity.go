// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCurrentRelativeHumidity = "10"

type CurrentRelativeHumidity struct {
	*Float
}

func NewCurrentRelativeHumidity() *CurrentRelativeHumidity {
	c := NewFloat(TypeCurrentRelativeHumidity)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxPercentage)
	c.SetStepValue(1)
	c.SetValue(0)
	c.Unit = UnitPercentage

	return &CurrentRelativeHumidity{c}
}
