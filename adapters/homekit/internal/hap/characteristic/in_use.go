// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	InUseNotInUse int = 0
	InUseInUse    int = 1
)

const TypeInUse = "D2"

type InUse struct {
	*Int
}

func NewInUse() *InUse {
	c := NewInt(TypeInUse)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &InUse{c}
}
