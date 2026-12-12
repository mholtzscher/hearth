// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	LockPhysicalControlsControlLockDisabled int = 0
	LockPhysicalControlsControlLockEnabled  int = 1
)

const TypeLockPhysicalControls = "A7"

type LockPhysicalControls struct {
	*Int
}

func NewLockPhysicalControls() *LockPhysicalControls {
	c := NewInt(TypeLockPhysicalControls)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionWrite, PermissionEvents}

	c.mustSetInitialValue(0)

	return &LockPhysicalControls{c}
}
