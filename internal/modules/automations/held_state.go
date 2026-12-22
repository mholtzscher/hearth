package automations

import (
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// HeldStateCandidate carries prepared Conditions only for an unexpired final stage.
type HeldStateCandidate struct {
	FinalStage bool
	Conditions *Condition
}

// HeldStateDuration converts a validated held-state duration without allowing
// an integer overflow in [time.Duration]'s nanosecond representation.
func HeldStateDuration(seconds int64) (time.Duration, error) {
	if seconds < 1 || seconds > 2_592_000 {
		return 0, invalid("held state duration must be between 1 and 2592000 seconds")
	}
	return time.Duration(seconds) * time.Second, nil
}

// MatchHeldState compares a retained State value with every predicate in one
// sequence stage. Missing/incompatible selected values are non-matches;
// malformed stored JSON remains a comparison error.
func MatchHeldState(stage SequenceStage, value devices.Value) (bool, error) {
	if _, err := validateSequenceStageFields(stage); err != nil {
		return false, err
	}
	for _, comparison := range stage.Comparisons {
		matched, err := MatchObservationComparison(comparison, value)
		if err != nil || !matched {
			return false, err
		}
	}
	return true, nil
}
