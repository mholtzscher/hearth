// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const TypePairingFeatures = "4F"

type PairingFeatures struct {
	*Int
}

func NewPairingFeatures() *PairingFeatures {
	c := NewInt(TypePairingFeatures)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead}

	c.mustSetInitialValue(0)

	return &PairingFeatures{c}
}
