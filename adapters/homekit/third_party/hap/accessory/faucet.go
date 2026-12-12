// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type Faucet struct {
	*A
	Faucet *service.Faucet
}

// NewFaucet returns an outlet accessory.
func NewFaucet(info Info) *Faucet {
	a := Faucet{}
	a.A = New(info, TypeFaucet)

	a.Faucet = service.NewFaucet()
	a.AddS(a.Faucet.S)

	return &a
}
