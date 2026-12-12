// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	VolumeControlTypeNone                int = 0
	VolumeControlTypeRelative            int = 1
	VolumeControlTypeRelativeWithCurrent int = 2
	VolumeControlTypeAbsolute            int = 3
)

const TypeVolumeControlType = "E9"

type VolumeControlType struct {
	*Int
}

func NewVolumeControlType() *VolumeControlType {
	c := NewInt(TypeVolumeControlType)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(VolumeControlTypeAbsolute)
	c.SetStepValue(1)
	c.mustSetInitialValue(0)

	return &VolumeControlType{c}
}
