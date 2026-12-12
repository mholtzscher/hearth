// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeImageRotation = "11E"

type ImageRotation struct {
	*Float
}

func NewImageRotation() *ImageRotation {
	const maximum = 270
	const step = 90

	c := NewFloat(TypeImageRotation)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)
	c.SetStepValue(step)
	c.SetValue(0)
	c.Unit = UnitArcDegrees

	return &ImageRotation{c}
}
