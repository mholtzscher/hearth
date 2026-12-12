// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeStatelessProgrammableSwitch = "89"

type StatelessProgrammableSwitch struct {
	*S

	ProgrammableSwitchEvent *characteristic.ProgrammableSwitchEvent
}

func NewStatelessProgrammableSwitch() *StatelessProgrammableSwitch {
	s := StatelessProgrammableSwitch{}
	s.S = New(TypeStatelessProgrammableSwitch)

	s.ProgrammableSwitchEvent = characteristic.NewProgrammableSwitchEvent()
	s.AddC(s.ProgrammableSwitchEvent.C)

	return &s
}
