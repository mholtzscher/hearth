// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/service"
)

type AirPurifier struct {
	*A

	AirPurifier *service.AirPurifier
}

// NewAirPurifier returns a air purifier accessory.
func NewAirPurifier(info Info) *AirPurifier {
	a := AirPurifier{A: New(info, TypeAirPurifier)}

	a.AirPurifier = service.NewAirPurifier()
	a.AddS(a.AirPurifier.S)

	return &a
}
