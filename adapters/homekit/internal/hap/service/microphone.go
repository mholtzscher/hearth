// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeMicrophone = "112"

type Microphone struct {
	*S

	Volume *characteristic.Volume
	Mute   *characteristic.Mute
}

func NewMicrophone() *Microphone {
	s := Microphone{S: New(TypeMicrophone)}

	s.Volume = characteristic.NewVolume()
	s.AddC(s.Volume.C)

	s.Mute = characteristic.NewMute()
	s.AddC(s.Mute.C)

	return &s
}
