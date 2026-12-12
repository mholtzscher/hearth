// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeNitrogenDioxideDensity = "C4"

type NitrogenDioxideDensity struct {
	*Float
}

func NewNitrogenDioxideDensity() *NitrogenDioxideDensity {
	c := NewFloat(TypeNitrogenDioxideDensity)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxPollutantDensity)
	c.SetStepValue(1)
	c.SetValue(0)

	return &NitrogenDioxideDensity{c}
}
