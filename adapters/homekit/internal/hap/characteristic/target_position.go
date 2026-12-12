// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeTargetPosition = "7C"

type TargetPosition struct {
	*Int
}

func NewTargetPosition() *TargetPosition {
	c := NewInt(TypeTargetPosition)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxPercentage)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)
	c.Unit = UnitPercentage

	return &TargetPosition{c}
}
