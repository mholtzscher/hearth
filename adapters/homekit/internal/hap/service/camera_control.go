// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeCameraControl = "111"

type CameraControl struct {
	*S

	On *characteristic.On
}

func NewCameraControl() *CameraControl {
	s := CameraControl{S: New(TypeCameraControl)}

	s.On = characteristic.NewOn()
	s.AddC(s.On.C)

	return &s
}
