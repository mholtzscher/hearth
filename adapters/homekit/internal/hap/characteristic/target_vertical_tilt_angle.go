// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeTargetVerticalTiltAngle = "7D"

type TargetVerticalTiltAngle struct {
	*Int
}

func NewTargetVerticalTiltAngle() *TargetVerticalTiltAngle {
	c := NewInt(TypeTargetVerticalTiltAngle)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(-maxTiltDegrees)
	c.SetMaxValue(maxTiltDegrees)
	c.SetStepValue(1)
	c.mustSetInitialValue(-maxTiltDegrees)
	c.Unit = UnitArcDegrees

	return &TargetVerticalTiltAngle{c}
}
