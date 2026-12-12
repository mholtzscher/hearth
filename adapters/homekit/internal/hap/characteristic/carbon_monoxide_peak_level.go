// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCarbonMonoxidePeakLevel = "91"

type CarbonMonoxidePeakLevel struct {
	*Float
}

func NewCarbonMonoxidePeakLevel() *CarbonMonoxidePeakLevel {
	const maximum = 100

	c := NewFloat(TypeCarbonMonoxidePeakLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)

	c.SetValue(0)

	return &CarbonMonoxidePeakLevel{c}
}
