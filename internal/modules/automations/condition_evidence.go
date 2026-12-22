package automations

import (
	"encoding/json"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// ConditionEvidence records the observed inputs and result of one Condition leaf.
//
//sumtype:decl
type ConditionEvidence interface{ isConditionEvidence() }

// ObservationEvidence identifies the Observation underlying retained State.
type ObservationEvidence struct {
	ObservationID devices.ObservationID `json:"observation_id"`
	ObservedAt    time.Time             `json:"observed_at"`
}

// KnownStateEvidence records a comparable selected value and its result.
type KnownStateEvidence struct {
	Matched       bool
	Observation   ObservationEvidence
	SelectedValue json.RawMessage
}

// UnknownStateEvidence explains why a State comparison could not be decided.
// A nil SelectedValue is absent; JSON null is a selected value.
type UnknownStateEvidence struct {
	Reason        ConditionUnknownReason
	Observation   *ObservationEvidence
	SelectedValue json.RawMessage
}

const localMinuteLayout = time.DateOnly + "T" + minuteLayout

// DateTimeEvidence records the household clock reading at evaluation.
type DateTimeEvidence struct {
	LocalTime     string
	Timezone      string
	OffsetSeconds int
	Matched       bool
}

func (DateTimeEvidence) isConditionEvidence() {}

// TriggerMatchEvidence records the configured-order match intersection.
type TriggerMatchEvidence struct{ MatchedTriggerIDs []TriggerID }
type ExpressionMatchEvidence struct{ Matched bool }

func (ExpressionMatchEvidence) isConditionEvidence() {}

func (KnownStateEvidence) isConditionEvidence()   {}
func (UnknownStateEvidence) isConditionEvidence() {}
func (TriggerMatchEvidence) isConditionEvidence() {}

// Result derives the leaf result from supported evidence values.
func (node ConditionNodeResult) Result() ConditionResult {
	switch evidence := node.Evidence.(type) {
	case DateTimeEvidence:
		return conditionResultFromMatch(evidence.Matched)
	case ExpressionMatchEvidence:
		return conditionResultFromMatch(evidence.Matched)
	case KnownStateEvidence:
		return conditionResultFromMatch(evidence.Matched)
	case UnknownStateEvidence:
		return ConditionUnknown
	case TriggerMatchEvidence:
		return conditionResultFromMatch(len(evidence.MatchedTriggerIDs) > 0)
	default:
		return ""
	}
}
