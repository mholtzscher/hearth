// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeCarbonDioxideSensor = "97"

type CarbonDioxideSensor struct {
	*S

	CarbonDioxideDetected *characteristic.CarbonDioxideDetected
}

func NewCarbonDioxideSensor() *CarbonDioxideSensor {
	s := CarbonDioxideSensor{S: New(TypeCarbonDioxideSensor)}

	s.CarbonDioxideDetected = characteristic.NewCarbonDioxideDetected()
	s.AddC(s.CarbonDioxideDetected.C)

	return &s
}
