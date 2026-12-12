// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	SlatTypeHorizontal int = 0
	SlatTypeVertical   int = 1
)

const TypeSlatType = "C0"

type SlatType struct {
	*Int
}

func NewSlatType() *SlatType {
	c := NewInt(TypeSlatType)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead}

	c.mustSetInitialValue(0)

	return &SlatType{c}
}
