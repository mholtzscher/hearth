// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	InputDeviceTypeOther       int = 0
	InputDeviceTypeTv          int = 1
	InputDeviceTypeRecording   int = 2
	InputDeviceTypeTuner       int = 3
	InputDeviceTypePlayback    int = 4
	InputDeviceTypeAudioSystem int = 5
)

const TypeInputDeviceType = "DC"

type InputDeviceType struct {
	*Int
}

func NewInputDeviceType() *InputDeviceType {
	c := NewInt(TypeInputDeviceType)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(InputDeviceTypeAudioSystem)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &InputDeviceType{c}
}
