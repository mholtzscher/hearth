// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeRemainingDuration = "D4"

type RemainingDuration struct {
	*Int
}

func NewRemainingDuration() *RemainingDuration {
	c := NewInt(TypeRemainingDuration)
	c.Format = FormatUInt32
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxDurationSeconds)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &RemainingDuration{c}
}
