// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeFilterMaintenance = "BA"

type FilterMaintenance struct {
	*S

	FilterChangeIndication *characteristic.FilterChangeIndication
}

func NewFilterMaintenance() *FilterMaintenance {
	s := FilterMaintenance{S: New(TypeFilterMaintenance)}

	s.FilterChangeIndication = characteristic.NewFilterChangeIndication()
	s.AddC(s.FilterChangeIndication.C)

	return &s
}
