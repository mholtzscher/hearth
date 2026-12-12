// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	AirParticulateSize2_5Micrometers int = 0
	AirParticulateSize10Micrometers  int = 1
)

const TypeAirParticulateSize = "65"

type AirParticulateSize struct {
	*Int
}

func NewAirParticulateSize() *AirParticulateSize {
	c := NewInt(TypeAirParticulateSize)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &AirParticulateSize{c}
}
