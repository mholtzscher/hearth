// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	TargetSlatStateManual int = 0
	TargetSlatStateAuto   int = 1
)

const TypeTargetSlatState = "BE"

type TargetSlatState struct {
	*Int
}

func NewTargetSlatState() *TargetSlatState {
	c := NewInt(TypeTargetSlatState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}

	c.mustSetInitialValue(0)

	return &TargetSlatState{c}
}
