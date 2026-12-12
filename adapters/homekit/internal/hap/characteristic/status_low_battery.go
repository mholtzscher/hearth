// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	StatusLowBatteryBatteryLevelNormal int = 0
	StatusLowBatteryBatteryLevelLow    int = 1
)

const TypeStatusLowBattery = "79"

type StatusLowBattery struct {
	*Int
}

func NewStatusLowBattery() *StatusLowBattery {
	c := NewInt(TypeStatusLowBattery)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &StatusLowBattery{c}
}
