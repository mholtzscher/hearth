// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

const TypeHeartBeat = "24A"

type HeartBeat struct {
	*Int
}

func NewHeartBeat() *HeartBeat {
	c := NewInt(TypeHeartBeat)
	c.Format = FormatUInt32
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.mustSetInitialValue(0)

	return &HeartBeat{c}
}
