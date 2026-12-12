// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCurrentVerticalTiltAngle = "6E"

type CurrentVerticalTiltAngle struct {
	*Int
}

func NewCurrentVerticalTiltAngle() *CurrentVerticalTiltAngle {
	c := NewInt(TypeCurrentVerticalTiltAngle)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(-maxTiltDegrees)
	c.SetMaxValue(maxTiltDegrees)
	c.SetStepValue(1)
	c.mustSetInitialValue(-maxTiltDegrees)
	c.Unit = UnitArcDegrees

	return &CurrentVerticalTiltAngle{c}
}
