// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type Lightbulb struct {
	*A
	Lightbulb *service.Lightbulb
}

// NewLightbulb returns an light bulb accessory.
func NewLightbulb(info Info) *Lightbulb {
	a := Lightbulb{}
	a.A = New(info, TypeLightbulb)

	a.Lightbulb = service.NewLightbulb()
	a.AddS(a.Lightbulb.S)

	return &a
}
