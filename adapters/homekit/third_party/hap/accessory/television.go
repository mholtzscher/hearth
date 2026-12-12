// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"
)

type Television struct {
	*A
	Television *service.Television
	Speaker    *service.Speaker
}

// NewTelevision returns a television accessory.
func NewTelevision(info Info) *Television {
	a := Television{}
	a.A = New(info, TypeTelevision)

	a.Television = service.NewTelevision()
	a.AddS(a.Television.S)

	a.Speaker = service.NewSpeaker()
	a.AddS(a.Speaker.S)

	return &a
}
