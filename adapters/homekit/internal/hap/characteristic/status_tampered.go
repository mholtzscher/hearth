// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	StatusTamperedNotTampered int = 0
	StatusTamperedTampered    int = 1
)

const TypeStatusTampered = "7A"

type StatusTampered struct {
	*Int
}

func NewStatusTampered() *StatusTampered {
	c := NewInt(TypeStatusTampered)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &StatusTampered{c}
}
