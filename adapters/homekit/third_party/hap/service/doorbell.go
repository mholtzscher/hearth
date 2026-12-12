// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeDoorbell = "121"

type Doorbell struct {
	*S

	ProgrammableSwitchEvent *characteristic.ProgrammableSwitchEvent
}

func NewDoorbell() *Doorbell {
	s := Doorbell{}
	s.S = New(TypeDoorbell)

	s.ProgrammableSwitchEvent = characteristic.NewProgrammableSwitchEvent()
	s.AddC(s.ProgrammableSwitchEvent.C)

	return &s
}
