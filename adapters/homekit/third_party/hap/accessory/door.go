// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type Door struct {
	*A
	Door *service.Door
}

// NewDoor returns a door accessory.
func NewDoor(info Info) *Door {
	a := Door{}
	a.A = New(info, TypeDoor)

	a.Door = service.NewDoor()
	a.AddS(a.Door.S)

	return &a
}
