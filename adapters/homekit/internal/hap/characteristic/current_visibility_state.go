// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	CurrentVisibilityStateShown  int = 0
	CurrentVisibilityStateHidden int = 1
)

const TypeCurrentVisibilityState = "135"

type CurrentVisibilityState struct {
	*Int
}

func NewCurrentVisibilityState() *CurrentVisibilityState {
	const maximum = 3

	c := NewInt(TypeCurrentVisibilityState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &CurrentVisibilityState{c}
}
