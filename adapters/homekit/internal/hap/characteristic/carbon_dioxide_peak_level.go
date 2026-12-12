// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCarbonDioxidePeakLevel = "94"

type CarbonDioxidePeakLevel struct {
	*Float
}

func NewCarbonDioxidePeakLevel() *CarbonDioxidePeakLevel {
	const maximum = 100000

	c := NewFloat(TypeCarbonDioxidePeakLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)

	c.SetValue(0)

	return &CarbonDioxidePeakLevel{c}
}
