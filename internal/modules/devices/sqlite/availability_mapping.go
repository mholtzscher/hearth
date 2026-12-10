package sqlite

import (
	"database/sql"
	"fmt"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/sqlite/dbsqlc"
)

// availabilityTransition is one retained effective-availability transition
// without the columns the timeline read does not use.
type availabilityTransition struct {
	at         time.Time
	status     devices.EntityAvailabilityStatus
	reasonCode string
}

// availabilityTransitionFromSeed converts the newest transition before a read
// range into the interval opener.
func availabilityTransitionFromSeed(
	row dbsqlc.AvailabilityTransitionSeedRow,
) (availabilityTransition, error) {
	return newAvailabilityTransition(row.Status, row.ReasonCode, row.ObservedAt)
}

// availabilityTransitionFromRange converts one transition inside a read range.
func availabilityTransitionFromRange(
	row dbsqlc.AvailabilityTransitionsInRangeRow,
) (availabilityTransition, error) {
	return newAvailabilityTransition(row.Status, row.ReasonCode, row.ObservedAt)
}

// newAvailabilityTransition validates the retained status and time the
// transition contributes to a timeline; SQL constrains the row shape.
func newAvailabilityTransition(
	status string,
	reasonCode sql.NullString,
	observedAt string,
) (availabilityTransition, error) {
	parsedStatus, err := devices.ParseEntityAvailabilityStatus(status)
	if err != nil {
		return availabilityTransition{}, fmt.Errorf("decode availability transition status: %w", err)
	}
	at, err := parseTime(observedAt)
	if err != nil {
		return availabilityTransition{}, fmt.Errorf("decode availability transition time: %w", err)
	}
	return availabilityTransition{
		at: at.UTC(), status: parsedStatus, reasonCode: reasonCode.String,
	}, nil
}
