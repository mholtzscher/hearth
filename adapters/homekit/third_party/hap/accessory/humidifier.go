// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type Humidifier struct {
	*A
	Humidifier *service.Humidifier
}

// NewHumidifier returns an outlet accessory.
func NewHumidifier(info Info) *Humidifier {
	a := Humidifier{}
	a.A = New(info, TypeHumidifier)

	a.Humidifier = service.NewHumidifier()
	a.AddS(a.Humidifier.S)

	return &a
}
