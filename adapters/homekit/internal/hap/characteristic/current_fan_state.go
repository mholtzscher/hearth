// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	CurrentFanStateInactive   int = 0
	CurrentFanStateIdle       int = 1
	CurrentFanStateBlowingAir int = 2
)

const TypeCurrentFanState = "AF"

type CurrentFanState struct {
	*Int
}

func NewCurrentFanState() *CurrentFanState {
	c := NewInt(TypeCurrentFanState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &CurrentFanState{c}
}
