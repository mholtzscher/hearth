package automations

import (
	"fmt"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// SequenceTrigger requires stages to be confirmed in order, optionally bounded from the first confirmation.
type SequenceTrigger struct {
	Stages        []SequenceStage
	WithinSeconds *int64
}

// StageEvidence records one confirmed stage in definition order.
type StageEvidence struct {
	StartedAt, DueAt, ConfirmedAt time.Time
}

// SequenceEvidence retains all confirmations for a completed Trigger.
type SequenceEvidence struct {
	TriggerID TriggerID
	Stages    []StageEvidence
	Deadline  *time.Time
}

// SequenceStatus is the one-based active stage on Automation detail.
type SequenceStatus struct {
	TriggerID TriggerID
	Stage     int
	Rearming  bool // Waiting for the final stage to stop matching.
	DueAt     *time.Time
	Deadline  *time.Time
}

func (trigger SequenceTrigger) clone() SequenceTrigger {
	trigger.Stages = slices.Clone(trigger.Stages)
	for i, stage := range trigger.Stages {
		trigger.Stages[i].Comparisons = cloneObservationComparisons(stage.Comparisons)
	}
	if trigger.WithinSeconds != nil {
		trigger.WithinSeconds = new(*trigger.WithinSeconds)
	}
	return trigger
}

func (evidence SequenceEvidence) clone() SequenceEvidence {
	evidence.Stages = slices.Clone(evidence.Stages)
	if evidence.Deadline != nil {
		evidence.Deadline = new(*evidence.Deadline)
	}
	return evidence
}

func validateSequenceTrigger(trigger SequenceTrigger) error {
	if len(trigger.Stages) < 1 || len(trigger.Stages) > 8 {
		return definitionIssue("/stages", "sequence needs 1 to 8 stages")
	}
	if trigger.WithinSeconds != nil {
		if len(trigger.Stages) == 1 {
			return definitionIssue("/within_seconds", "a sequence window requires at least two stages")
		}
		if _, err := SequenceDuration(*trigger.WithinSeconds); err != nil {
			return definitionIssue("/within_seconds", "sequence window must be between 1 and 2592000 seconds")
		}
	}
	for i, stage := range trigger.Stages {
		if field, err := validateSequenceStageFields(stage); err != nil {
			path := fmt.Sprintf("/stages/%d/%s", i, field)
			switch field {
			case sequenceStageEntityIDField:
				return definitionIssue(path, "invalid stage Entity ID")
			case "for_seconds":
				return definitionIssue(path, "stage duration must be between 1 and 2592000 seconds")
			default:
				return definitionIssue(path, "invalid stage comparisons")
			}
		}
	}
	return nil
}

const sequenceStageEntityIDField = "entity_id"

func validateSequenceStageFields(stage SequenceStage) (string, error) {
	if _, err := devices.ParseEntityID(string(stage.EntityID)); err != nil {
		return sequenceStageEntityIDField, fmt.Errorf("%w: sequence stage entity: %w", ErrInvalidAutomation, err)
	}
	if len(stage.Comparisons) < 1 || len(stage.Comparisons) > automationComparisonMaxCount {
		return "comparisons", fmt.Errorf(
			"%w: sequence stage needs 1 to %d comparisons",
			ErrInvalidAutomation, automationComparisonMaxCount,
		)
	}
	if _, err := SequenceDuration(stage.ForSeconds); err != nil {
		return "for_seconds", err
	}
	for _, comparison := range stage.Comparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return "comparisons", err
		}
	}
	return "", nil
}

// SequenceDuration converts a stage duration or sequence window without allowing
// an integer overflow in [time.Duration]'s nanosecond representation.
func SequenceDuration(seconds int64) (time.Duration, error) {
	if seconds < 1 || seconds > 2_592_000 {
		return 0, invalid("sequence duration must be between 1 and 2592000 seconds")
	}
	return time.Duration(seconds) * time.Second, nil
}

// MatchSequenceStage compares a retained State value with every predicate in one
// sequence stage. Missing/incompatible selected values are non-matches;
// malformed stored JSON remains a comparison error.
func MatchSequenceStage(stage SequenceStage, value devices.Value) (bool, error) {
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

func validateSequenceCauseMatches(evidence SequenceEvidence, matched []Trigger) error {
	if len(matched) != 1 || matched[0].ID != evidence.TriggerID {
		return invalid("sequence evidence disagrees with matched Trigger")
	}
	body, ok := matched[0].Body.(SequenceTrigger)
	if !ok || len(evidence.Stages) != len(body.Stages) {
		return invalid("sequence evidence disagrees with Trigger stages")
	}
	if _, err := ParseTriggerID(string(evidence.TriggerID)); err != nil {
		return err
	}
	return ValidateSequenceProgress(body, evidence.Stages, evidence.Deadline)
}

// ValidateSequenceProgress checks a retained prefix or a complete series of confirmations.
func ValidateSequenceProgress(body SequenceTrigger, stages []StageEvidence, deadline *time.Time) error {
	if err := validateSequenceTrigger(body); err != nil {
		return err
	}
	if len(stages) > len(body.Stages) {
		return invalid("too many sequence confirmations")
	}
	for i, stage := range stages {
		duration, err := SequenceDuration(body.Stages[i].ForSeconds)
		if err != nil || stage.StartedAt.IsZero() || stage.DueAt.IsZero() || stage.ConfirmedAt.IsZero() ||
			!stage.DueAt.Equal(stage.StartedAt.Add(duration)) || stage.ConfirmedAt.Before(stage.DueAt) ||
			(i > 0 && !stage.StartedAt.After(stages[i-1].ConfirmedAt)) {
			return invalid("invalid sequence evidence at stage %d", i+1)
		}
	}
	if len(stages) == 0 || body.WithinSeconds == nil {
		if deadline != nil {
			return invalid("unbounded sequence carries a deadline")
		}
		return nil
	}
	window, err := SequenceDuration(*body.WithinSeconds)
	if err != nil || deadline == nil || deadline.IsZero() ||
		!deadline.Equal(stages[0].ConfirmedAt.Add(window)) ||
		!stages[len(stages)-1].ConfirmedAt.Before(*deadline) {
		return invalid("sequence deadline disagrees with Trigger or confirmations")
	}
	return nil
}
