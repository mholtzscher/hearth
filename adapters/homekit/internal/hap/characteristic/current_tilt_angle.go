// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCurrentTiltAngle = "C1"

type CurrentTiltAngle struct {
	*Int
}

func NewCurrentTiltAngle() *CurrentTiltAngle {
	c := NewInt(TypeCurrentTiltAngle)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(-maxTiltDegrees)
	c.SetMaxValue(maxTiltDegrees)
	c.SetStepValue(1)
	c.mustSetInitialValue(-maxTiltDegrees)
	c.Unit = UnitArcDegrees

	return &CurrentTiltAngle{c}
}
