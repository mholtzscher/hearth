// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeLightbulb = "43"

type Lightbulb struct {
	*S

	On *characteristic.On
}

func NewLightbulb() *Lightbulb {
	s := Lightbulb{S: New(TypeLightbulb)}

	s.On = characteristic.NewOn()
	s.AddC(s.On.C)

	return &s
}
