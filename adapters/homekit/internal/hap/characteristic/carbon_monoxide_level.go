// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCarbonMonoxideLevel = "90"

type CarbonMonoxideLevel struct {
	*Float
}

func NewCarbonMonoxideLevel() *CarbonMonoxideLevel {
	const maximum = 100

	c := NewFloat(TypeCarbonMonoxideLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)

	c.SetValue(0)

	return &CarbonMonoxideLevel{c}
}
