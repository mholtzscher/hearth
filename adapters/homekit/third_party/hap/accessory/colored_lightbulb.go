// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type ColoredLightbulb struct {
	*A
	Lightbulb *service.ColoredLightbulb
}

// NewLightbulb returns an light bulb accessory.
func NewColoredLightbulb(info Info) *ColoredLightbulb {
	a := ColoredLightbulb{}
	a.A = New(info, TypeLightbulb)

	a.Lightbulb = service.NewColoredLightbulb()
	a.AddS(a.Lightbulb.S)

	return &a
}
