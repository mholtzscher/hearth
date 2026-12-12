// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeAirQualitySensor = "8D"

type AirQualitySensor struct {
	*S

	AirQuality *characteristic.AirQuality
}

func NewAirQualitySensor() *AirQualitySensor {
	s := AirQualitySensor{S: New(TypeAirQualitySensor)}

	s.AirQuality = characteristic.NewAirQuality()
	s.AddC(s.AirQuality.C)

	return &s
}
