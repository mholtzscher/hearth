package automations

import (
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// HeldAvailabilityEvidence records the window and the status found at expiry.
type HeldAvailabilityEvidence struct {
	TriggerID  TriggerID
	StartedAt  time.Time
	DueAt      time.Time
	Status     devices.EntityAvailabilityStatus
	ReasonCode string // empty when the status carries none
}

// MatchHeldAvailability reports whether an effective status satisfies one Trigger.
func MatchHeldAvailability(trigger HeldAvailabilityTrigger, status devices.EntityAvailabilityStatus) bool {
	if validateHeldAvailabilityTrigger(trigger) != nil {
		return false
	}
	return slices.Contains(trigger.Statuses, status)
}
