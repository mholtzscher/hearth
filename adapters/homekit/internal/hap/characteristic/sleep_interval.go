// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

const TypeSleepInterval = "23A"

type SleepInterval struct {
	*Int
}

func NewSleepInterval() *SleepInterval {
	const maximum = 67108863

	c := NewInt(TypeSleepInterval)
	c.Format = FormatUInt32
	c.Permissions = []string{PermissionRead}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &SleepInterval{c}
}
