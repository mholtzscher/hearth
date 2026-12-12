// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeHumidifierDehumidifier = "BD"

type HumidifierDehumidifier struct {
	*S

	CurrentRelativeHumidity            *characteristic.CurrentRelativeHumidity
	CurrentHumidifierDehumidifierState *characteristic.CurrentHumidifierDehumidifierState
	TargetHumidifierDehumidifierState  *characteristic.TargetHumidifierDehumidifierState
	Active                             *characteristic.Active
}

func NewHumidifierDehumidifier() *HumidifierDehumidifier {
	s := HumidifierDehumidifier{S: New(TypeHumidifierDehumidifier)}

	s.CurrentRelativeHumidity = characteristic.NewCurrentRelativeHumidity()
	s.AddC(s.CurrentRelativeHumidity.C)

	s.CurrentHumidifierDehumidifierState = characteristic.NewCurrentHumidifierDehumidifierState()
	s.CurrentHumidifierDehumidifierState.ValidVals = []int{
		characteristic.CurrentHumidifierDehumidifierStateInactive,
		characteristic.CurrentHumidifierDehumidifierStateIdle,
		characteristic.CurrentHumidifierDehumidifierStateHumidifying,
		characteristic.CurrentHumidifierDehumidifierStateDehumidifying,
	}
	s.AddC(s.CurrentHumidifierDehumidifierState.C)

	s.TargetHumidifierDehumidifierState = characteristic.NewTargetHumidifierDehumidifierState()
	s.TargetHumidifierDehumidifierState.ValidVals = []int{
		characteristic.TargetHumidifierDehumidifierStateHumidifierOrDehumidifier,
		characteristic.TargetHumidifierDehumidifierStateHumidifier,
		characteristic.TargetHumidifierDehumidifierStateDehumidifier,
	}
	s.AddC(s.TargetHumidifierDehumidifierState.C)

	s.Active = characteristic.NewActive()
	s.AddC(s.Active.C)

	return &s
}

func newSingleModeHumidifierDehumidifier(current, target int) *HumidifierDehumidifier {
	s := NewHumidifierDehumidifier()
	s.CurrentHumidifierDehumidifierState.ValidVals = []int{
		characteristic.CurrentHumidifierDehumidifierStateInactive,
		characteristic.CurrentHumidifierDehumidifierStateIdle,
		current,
	}
	s.TargetHumidifierDehumidifierState.ValidVals = []int{target}
	s.TargetHumidifierDehumidifierState.Val = target

	return s
}
