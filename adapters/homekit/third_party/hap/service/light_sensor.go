// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeLightSensor = "84"

type LightSensor struct {
	*S

	CurrentAmbientLightLevel *characteristic.CurrentAmbientLightLevel
}

func NewLightSensor() *LightSensor {
	s := LightSensor{}
	s.S = New(TypeLightSensor)

	s.CurrentAmbientLightLevel = characteristic.NewCurrentAmbientLightLevel()
	s.AddC(s.CurrentAmbientLightLevel.C)

	return &s
}
