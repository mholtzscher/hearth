// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypeFilterLifeLevel = "AB"

type FilterLifeLevel struct {
	*Float
}

func NewFilterLifeLevel() *FilterLifeLevel {
	const maximum = 100

	c := NewFloat(TypeFilterLifeLevel)
	c.Format = FormatFloat
	c.Permissions = []string{PermissionRead, PermissionEvents}
	c.SetMinValue(0)
	c.SetMaxValue(maximum)

	c.SetValue(0)

	return &FilterLifeLevel{c}
}
