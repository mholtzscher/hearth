// Modified by Hearth; see HEARTH.md in the HAP source root.

package characteristic

// THIS FILE IS AUTO-GENERATED

const (
	OccupancyDetectedOccupancyNotDetected int = 0
	OccupancyDetectedOccupancyDetected    int = 1
)

const TypeOccupancyDetected = "71"

type OccupancyDetected struct {
	*Int
}

func NewOccupancyDetected() *OccupancyDetected {
	c := NewInt(TypeOccupancyDetected)
	c.Format = FormatUInt8
	c.Permissions = []string{PermissionRead, PermissionEvents}

	c.mustSetInitialValue(0)

	return &OccupancyDetected{c}
}
