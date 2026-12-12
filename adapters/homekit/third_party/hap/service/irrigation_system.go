// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeIrrigationSystem = "CF"

type IrrigationSystem struct {
	*S

	Active      *characteristic.Active
	ProgramMode *characteristic.ProgramMode
	InUse       *characteristic.InUse
}

func NewIrrigationSystem() *IrrigationSystem {
	s := IrrigationSystem{}
	s.S = New(TypeIrrigationSystem)

	s.Active = characteristic.NewActive()
	s.AddC(s.Active.C)

	s.ProgramMode = characteristic.NewProgramMode()
	s.AddC(s.ProgramMode.C)

	s.InUse = characteristic.NewInUse()
	s.AddC(s.InUse.C)

	return &s
}
