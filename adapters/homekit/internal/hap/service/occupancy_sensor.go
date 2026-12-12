// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeOccupancySensor = "86"

type OccupancySensor struct {
	*S

	OccupancyDetected *characteristic.OccupancyDetected
}

func NewOccupancySensor() *OccupancySensor {
	s := OccupancySensor{S: New(TypeOccupancySensor)}

	s.OccupancyDetected = characteristic.NewOccupancyDetected()
	s.AddC(s.OccupancyDetected.C)

	return &s
}
