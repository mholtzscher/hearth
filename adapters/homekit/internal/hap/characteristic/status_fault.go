// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	StatusFaultNoFault      int = 0
	StatusFaultGeneralFault int = 1
)

const TypeStatusFault = "77"

type StatusFault struct {
	*Int
}

func NewStatusFault() *StatusFault {
	c := NewInt(TypeStatusFault)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &StatusFault{c}
}
