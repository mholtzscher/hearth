// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	FilterChangeIndicationFilterOK     int = 0
	FilterChangeIndicationChangeFilter int = 1
)

const TypeFilterChangeIndication = "AC"

type FilterChangeIndication struct {
	*Int
}

func NewFilterChangeIndication() *FilterChangeIndication {
	c := NewInt(TypeFilterChangeIndication)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &FilterChangeIndication{c}
}
