// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	SleepDiscoveryModeNotDiscoverable    int = 0
	SleepDiscoveryModeAlwaysDiscoverable int = 1
)

const TypeSleepDiscoveryMode = "E8"

type SleepDiscoveryMode struct {
	*Int
}

func NewSleepDiscoveryMode() *SleepDiscoveryMode {
	c := NewInt(TypeSleepDiscoveryMode)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(1)

	c.mustSetInitialValue(0)

	return &SleepDiscoveryMode{c}
}
