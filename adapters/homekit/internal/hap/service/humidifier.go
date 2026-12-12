// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

type Humidifier struct {
	*S

	CurrentRelativeHumidity             *characteristic.CurrentRelativeHumidity
	CurrentHumidifierDehumidifierState  *characteristic.CurrentHumidifierDehumidifierState
	TargetHumidifierDehumidifierState   *characteristic.TargetHumidifierDehumidifierState
	Active                              *characteristic.Active
	RelativeHumidityHumidifierThreshold *characteristic.RelativeHumidityHumidifierThreshold
}

func NewHumidifier() *Humidifier {
	base := newSingleModeHumidifierDehumidifier(
		characteristic.CurrentHumidifierDehumidifierStateHumidifying,
		characteristic.TargetHumidifierDehumidifierStateHumidifier,
	)
	s := Humidifier{
		S:                                   base.S,
		CurrentRelativeHumidity:             base.CurrentRelativeHumidity,
		CurrentHumidifierDehumidifierState:  base.CurrentHumidifierDehumidifierState,
		TargetHumidifierDehumidifierState:   base.TargetHumidifierDehumidifierState,
		Active:                              base.Active,
		RelativeHumidityHumidifierThreshold: characteristic.NewRelativeHumidityHumidifierThreshold(),
	}
	s.AddC(s.RelativeHumidityHumidifierThreshold.C)

	return &s
}
