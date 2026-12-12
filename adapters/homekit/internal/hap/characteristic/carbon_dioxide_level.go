// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCarbonDioxideLevel = "93"

type CarbonDioxideLevel struct {
	*Float
}

func NewCarbonDioxideLevel() *CarbonDioxideLevel {
	const maximum = 100000

	c := NewFloat(TypeCarbonDioxideLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)

	c.SetValue(0)

	return &CarbonDioxideLevel{c}
}
