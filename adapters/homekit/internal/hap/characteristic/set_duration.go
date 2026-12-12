// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeSetDuration = "D3"

type SetDuration struct {
	*Int
}

func NewSetDuration() *SetDuration {
	c := NewInt(TypeSetDuration)
	c.Format = FormatUInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxDurationSeconds)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &SetDuration{c}
}
