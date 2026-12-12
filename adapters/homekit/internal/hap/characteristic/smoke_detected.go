// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	SmokeDetectedSmokeNotDetected int = 0
	SmokeDetectedSmokeDetected    int = 1
)

const TypeSmokeDetected = "76"

type SmokeDetected struct {
	*Int
}

func NewSmokeDetected() *SmokeDetected {
	c := NewInt(TypeSmokeDetected)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &SmokeDetected{c}
}
