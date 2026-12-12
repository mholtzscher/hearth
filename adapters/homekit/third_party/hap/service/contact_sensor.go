// Modified by Hearth; see HEARTH.md in the HAP source root.

// THIS FILE IS AUTO-GENERATED
package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/characteristic"
)

const TypeContactSensor = "80"

type ContactSensor struct {
	*S

	ContactSensorState *characteristic.ContactSensorState
}

func NewContactSensor() *ContactSensor {
	s := ContactSensor{}
	s.S = New(TypeContactSensor)

	s.ContactSensorState = characteristic.NewContactSensorState()
	s.AddC(s.ContactSensorState.C)

	return &s
}
