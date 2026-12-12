// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	SecuritySystemCurrentStateStayArm        int = 0
	SecuritySystemCurrentStateAwayArm        int = 1
	SecuritySystemCurrentStateNightArm       int = 2
	SecuritySystemCurrentStateDisarmed       int = 3
	SecuritySystemCurrentStateAlarmTriggered int = 4
)

const TypeSecuritySystemCurrentState = "66"

type SecuritySystemCurrentState struct {
	*Int
}

func NewSecuritySystemCurrentState() *SecuritySystemCurrentState {
	c := NewInt(TypeSecuritySystemCurrentState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &SecuritySystemCurrentState{c}
}
