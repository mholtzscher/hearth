// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeBatteryLevel = "68"

type BatteryLevel struct {
	*Int
}

func NewBatteryLevel() *BatteryLevel {
	c := NewInt(TypeBatteryLevel)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maxPercentage)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)
	c.Unit = UnitPercentage

	return &BatteryLevel{c}
}
