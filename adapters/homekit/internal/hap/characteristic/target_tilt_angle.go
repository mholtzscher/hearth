// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeTargetTiltAngle = "C2"

type TargetTiltAngle struct {
	*Int
}

func NewTargetTiltAngle() *TargetTiltAngle {
	c := NewInt(TypeTargetTiltAngle)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(-maxTiltDegrees)
	c.SetMaxValue(maxTiltDegrees)
	c.SetStepValue(1)
	c.mustSetInitialValue(-maxTiltDegrees)
	c.Unit = UnitArcDegrees

	return &TargetTiltAngle{c}
}
