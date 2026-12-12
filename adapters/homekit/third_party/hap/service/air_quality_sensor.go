// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeAirQualitySensor = "8D"

type AirQualitySensor struct {
	*S

	AirQuality *characteristic.AirQuality
}

func NewAirQualitySensor() *AirQualitySensor {
	s := AirQualitySensor{}
	s.S = New(TypeAirQualitySensor)

	s.AirQuality = characteristic.NewAirQuality()
	s.AddC(s.AirQuality.C)

	return &s
}
