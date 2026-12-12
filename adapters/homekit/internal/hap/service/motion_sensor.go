// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeMotionSensor = "85"

type MotionSensor struct {
	*S

	MotionDetected *characteristic.MotionDetected
}

func NewMotionSensor() *MotionSensor {
	s := MotionSensor{S: New(TypeMotionSensor)}

	s.MotionDetected = characteristic.NewMotionDetected()
	s.AddC(s.MotionDetected.C)

	return &s
}
