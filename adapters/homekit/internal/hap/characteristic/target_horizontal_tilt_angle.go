// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeTargetHorizontalTiltAngle = "7B"

type TargetHorizontalTiltAngle struct {
	*Int
}

func NewTargetHorizontalTiltAngle() *TargetHorizontalTiltAngle {
	c := NewInt(TypeTargetHorizontalTiltAngle)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(-maxTiltDegrees)
	c.SetMaxValue(maxTiltDegrees)
	c.SetStepValue(1)
	c.mustSetInitialValue(-maxTiltDegrees)
	c.Unit = UnitArcDegrees

	return &TargetHorizontalTiltAngle{c}
}
