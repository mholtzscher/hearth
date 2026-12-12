// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

type Cooler struct {
	*S

	Active                      *characteristic.Active
	CurrentHeaterCoolerState    *characteristic.CurrentHeaterCoolerState
	TargetHeaterCoolerState     *characteristic.TargetHeaterCoolerState
	CurrentTemperature          *characteristic.CurrentTemperature
	CoolingThresholdTemperature *characteristic.CoolingThresholdTemperature
}

func NewCooler() *Cooler {
	base := newSingleModeHeaterCooler(
		characteristic.CurrentHeaterCoolerStateCooling,
		characteristic.TargetHeaterCoolerStateCool,
	)
	s := Cooler{
		S:                           base.S,
		Active:                      base.Active,
		CurrentHeaterCoolerState:    base.CurrentHeaterCoolerState,
		TargetHeaterCoolerState:     base.TargetHeaterCoolerState,
		CurrentTemperature:          base.CurrentTemperature,
		CoolingThresholdTemperature: characteristic.NewCoolingThresholdTemperature(),
	}
	s.AddC(s.CoolingThresholdTemperature.C)

	return &s
}
