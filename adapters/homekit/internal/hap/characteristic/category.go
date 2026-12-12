// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeCategory = "A3"

type Category struct {
	*Int
}

func NewCategory() *Category {
	const maximum = 16

	c := NewInt(TypeCategory)
	c.Format = FormatUInt16
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(1)
	c.SetMaxValue(maximum)
	c.SetStepValue(1)
	c.Val = 1

	return &Category{c}
}
