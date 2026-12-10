package automations

import (
	"encoding/json"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// HeldBaselineEvidence records the window, the reading and the Baseline used at expiry.
type HeldBaselineEvidence struct {
	TriggerID TriggerID
	StartedAt time.Time
	DueAt     time.Time
	Value     float64
	Threshold float64
	Baseline  Baseline
}

// HeldBaselineMatch records the numeric reading and threshold one evaluation compared.
type HeldBaselineMatch struct {
	Matched   bool
	Reading   float64
	Threshold float64
}

// heldBaselineThreshold is the Baseline threshold for one Trigger direction.
func heldBaselineThreshold(trigger HeldBaselineTrigger, baseline Baseline) float64 {
	if trigger.Direction == BaselineBelow {
		return baseline.Center - trigger.Deviations*baseline.Spread
	}
	return baseline.Center + trigger.Deviations*baseline.Spread
}

// MatchHeldBaseline compares the selected reading with the Baseline threshold for
// its direction. A missing Baseline, an absent pointer, or a non-numeric selected
// value is a non-match; malformed stored JSON remains a decode error.
func MatchHeldBaseline(
	trigger HeldBaselineTrigger,
	value devices.Value,
	baseline Baseline,
	exists bool,
) (HeldBaselineMatch, error) {
	if err := validateHeldBaselineTrigger(trigger); err != nil {
		return HeldBaselineMatch{}, err
	}
	if !exists {
		return HeldBaselineMatch{}, nil
	}
	document, err := decodeJSONValue(json.RawMessage(value))
	if err != nil {
		return HeldBaselineMatch{}, err
	}
	tokens, err := parseJSONPointer(trigger.Pointer)
	if err != nil {
		return HeldBaselineMatch{}, err
	}
	selected, found := lookupJSONPointer(document, tokens)
	if !found {
		return HeldBaselineMatch{}, nil
	}
	number, numeric := jsonNumberValue(selected)
	if !numeric {
		return HeldBaselineMatch{}, nil
	}
	reading, _ := number.Float64()
	if !isFinite(reading) {
		return HeldBaselineMatch{}, nil
	}
	threshold := heldBaselineThreshold(trigger, baseline)
	matched := reading > threshold
	if trigger.Direction == BaselineBelow {
		matched = reading < threshold
	}
	return HeldBaselineMatch{Matched: matched, Reading: reading, Threshold: threshold}, nil
}
