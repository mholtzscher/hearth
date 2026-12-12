// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	CurrentHeatingCoolingStateOff  int = 0
	CurrentHeatingCoolingStateHeat int = 1
	CurrentHeatingCoolingStateCool int = 2
)

const TypeCurrentHeatingCoolingState = "F"

type CurrentHeatingCoolingState struct {
	*Int
}

func NewCurrentHeatingCoolingState() *CurrentHeatingCoolingState {
	c := NewInt(TypeCurrentHeatingCoolingState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &CurrentHeatingCoolingState{c}
}
