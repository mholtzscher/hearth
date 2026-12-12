// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	CarbonMonoxideDetectedCOLevelsNormal   int = 0
	CarbonMonoxideDetectedCOLevelsAbnormal int = 1
)

const TypeCarbonMonoxideDetected = "69"

type CarbonMonoxideDetected struct {
	*Int
}

func NewCarbonMonoxideDetected() *CarbonMonoxideDetected {
	c := NewInt(TypeCarbonMonoxideDetected)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &CarbonMonoxideDetected{c}
}
