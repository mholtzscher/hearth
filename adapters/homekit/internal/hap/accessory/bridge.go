// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

type Bridge struct {
	*A
}

// NewBridge returns a bridge which implements model.Bridge.
func NewBridge(info Info) *Bridge {
	a := Bridge{A: New(info, TypeBridge)}

	return &a
}
