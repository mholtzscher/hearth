// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeDayOfTheWeek = "98"

type DayOfTheWeek struct {
	*Int
}

func NewDayOfTheWeek() *DayOfTheWeek {
	const maximum = 7

	c := NewInt(TypeDayOfTheWeek)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionWrite}
	c.SetMinValue(1)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.Val = 1

	return &DayOfTheWeek{c}
}
