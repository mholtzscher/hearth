// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	CurrentDoorStateOpen    int = 0
	CurrentDoorStateClosed  int = 1
	CurrentDoorStateOpening int = 2
	CurrentDoorStateClosing int = 3
	CurrentDoorStateStopped int = 4
)

const TypeCurrentDoorState = "E"

type CurrentDoorState struct {
	*Int
}

func NewCurrentDoorState() *CurrentDoorState {
	c := NewInt(TypeCurrentDoorState)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &CurrentDoorState{c}
}
