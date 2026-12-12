// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

type Dehumidifier struct {
	*S

	CurrentRelativeHumidity               *characteristic.CurrentRelativeHumidity
	CurrentHumidifierDehumidifierState    *characteristic.CurrentHumidifierDehumidifierState
	TargetHumidifierDehumidifierState     *characteristic.TargetHumidifierDehumidifierState
	Active                                *characteristic.Active
	RelativeHumidityDehumidifierThreshold *characteristic.RelativeHumidityDehumidifierThreshold
}

func NewDehumidifier() *Dehumidifier {
	base := newSingleModeHumidifierDehumidifier(
		characteristic.CurrentHumidifierDehumidifierStateDehumidifying,
		characteristic.TargetHumidifierDehumidifierStateDehumidifier,
	)
	s := Dehumidifier{
		S:                                     base.S,
		CurrentRelativeHumidity:               base.CurrentRelativeHumidity,
		CurrentHumidifierDehumidifierState:    base.CurrentHumidifierDehumidifierState,
		TargetHumidifierDehumidifierState:     base.TargetHumidifierDehumidifierState,
		Active:                                base.Active,
		RelativeHumidityDehumidifierThreshold: characteristic.NewRelativeHumidityDehumidifierThreshold(),
	}
	s.AddC(s.RelativeHumidityDehumidifierThreshold.C)

	return &s
}
