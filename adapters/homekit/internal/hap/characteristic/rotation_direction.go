// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	RotationDirectionClockwise        int = 0
	RotationDirectionCounterclockwise int = 1
)

const TypeRotationDirection = "28"

type RotationDirection struct {
	*Int
}

func NewRotationDirection() *RotationDirection {
	c := NewInt(TypeRotationDirection)
	c.Format = FormatInt32
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}

	c.mustSetInitialValue(0)

	return &RotationDirection{c}
}
