// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeLeakSensor = "83"

type LeakSensor struct {
	*S

	LeakDetected *characteristic.LeakDetected
}

func NewLeakSensor() *LeakSensor {
	s := LeakSensor{S: New(TypeLeakSensor)}

	s.LeakDetected = characteristic.NewLeakDetected()
	s.AddC(s.LeakDetected.C)

	return &s
}
