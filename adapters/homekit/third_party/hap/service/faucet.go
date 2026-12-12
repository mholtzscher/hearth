// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeFaucet = "D7"

type Faucet struct {
	*S

	Active *characteristic.Active
}

func NewFaucet() *Faucet {
	s := Faucet{}
	s.S = New(TypeFaucet)

	s.Active = characteristic.NewActive()
	s.AddC(s.Active.C)

	return &s
}
