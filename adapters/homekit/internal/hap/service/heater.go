// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

type Heater struct {
	*S

	Active                      *characteristic.Active
	CurrentHeaterCoolerState    *characteristic.CurrentHeaterCoolerState
	TargetHeaterCoolerState     *characteristic.TargetHeaterCoolerState
	CurrentTemperature          *characteristic.CurrentTemperature
	HeatingThresholdTemperature *characteristic.HeatingThresholdTemperature
}

func NewHeater() *Heater {
	base := newSingleModeHeaterCooler(
		characteristic.CurrentHeaterCoolerStateHeating,
		characteristic.TargetHeaterCoolerStateHeat,
	)
	s := Heater{
		S:                           base.S,
		Active:                      base.Active,
		CurrentHeaterCoolerState:    base.CurrentHeaterCoolerState,
		TargetHeaterCoolerState:     base.TargetHeaterCoolerState,
		CurrentTemperature:          base.CurrentTemperature,
		HeatingThresholdTemperature: characteristic.NewHeatingThresholdTemperature(),
	}
	s.AddC(s.HeatingThresholdTemperature.C)

	return &s
}
