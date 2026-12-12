// Modified by Hearth; see HEARTH.md in the HAP source root.

package service

import (
	"github.com/mholtzscher/hearth/adapters/homekit/internal/hap/characteristic"
)

const TypeAccessoryInformation = "3E"

type AccessoryInformation struct {
	*S

	Identify         *characteristic.Identify
	Manufacturer     *characteristic.Manufacturer
	Model            *characteristic.Model
	Name             *characteristic.Name
	SerialNumber     *characteristic.SerialNumber
	FirmwareRevision *characteristic.FirmwareRevision
}

func NewAccessoryInformation() *AccessoryInformation {
	s := AccessoryInformation{
		S:                New(TypeAccessoryInformation),
		Identify:         characteristic.NewIdentify(),
		Manufacturer:     characteristic.NewManufacturer(),
		Model:            characteristic.NewModel(),
		Name:             characteristic.NewName(),
		SerialNumber:     characteristic.NewSerialNumber(),
		FirmwareRevision: characteristic.NewFirmwareRevision(),
	}
	s.Cs = append(s.Cs,
		s.Identify.C,
		s.Manufacturer.C,
		s.Model.C,
		s.Name.C,
		s.SerialNumber.C,
		s.FirmwareRevision.C,
	)

	return &s
}
