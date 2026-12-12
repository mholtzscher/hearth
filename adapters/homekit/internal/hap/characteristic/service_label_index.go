// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeServiceLabelIndex = "CB"

type ServiceLabelIndex struct {
	*Int
}

func NewServiceLabelIndex() *ServiceLabelIndex {
	const maximum = 255

	c := NewInt(TypeServiceLabelIndex)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead}
	c.SetMinValue(1)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.mustSetInitialValue(1)

	return &ServiceLabelIndex{c}
}
