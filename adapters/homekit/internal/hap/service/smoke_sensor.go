// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeSmokeSensor = "87"

type SmokeSensor struct {
	*S

	SmokeDetected *characteristic.SmokeDetected
}

func NewSmokeSensor() *SmokeSensor {
	s := SmokeSensor{S: New(TypeSmokeSensor)}

	s.SmokeDetected = characteristic.NewSmokeDetected()
	s.AddC(s.SmokeDetected.C)

	return &s
}
