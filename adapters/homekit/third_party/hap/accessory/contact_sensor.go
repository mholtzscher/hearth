// Modified by Hearth; see HEARTH.md in the HAP source root.

package accessory

import "github.com/mholtzscher/hearth/adapters/homekit/third_party/hap/service"

type ContactSensor struct {
	*A
	ContactSensor *service.ContactSensor
}

// NewContactSensor implements a contact sensor.
func NewContactSensor(info Info) *ContactSensor {
	a := ContactSensor{}
	a.A = New(info, TypeSensor)

	a.ContactSensor = service.NewContactSensor()
	a.AddS(a.ContactSensor.S)

	return &a
}
