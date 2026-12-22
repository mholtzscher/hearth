package automations

import (
	"fmt"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// TriggerID is an author-supplied subject-safe slug identifying one Trigger within its own definition.
type TriggerID string

// TriggerKind is the closed discriminated family of one Automation Trigger.
type TriggerKind string

const (
	// TriggerKindObservation matches one accepted Observation Fact.
	TriggerKindObservation TriggerKind = "observation"
	// TriggerKindEntityEvent matches one accepted Entity Event Fact.
	TriggerKindEntityEvent TriggerKind = "entity_event"
	// TriggerKindSequence completes an ordered series of held States.
	TriggerKindSequence TriggerKind = "sequence"
	// TriggerKindCron matches a household-local minute, hour, and weekday rule.
	TriggerKindCron TriggerKind = "cron"
)

// ObservationTrigger matches an Observation Fact by Entity, disposition, and up
// to eight independent comparisons against each side of the transition.
type ObservationTrigger struct {
	EntityID            devices.EntityID
	Dispositions        []devices.ObservationDisposition
	PreviousComparisons []ObservationComparison
	Comparisons         []ObservationComparison
}

// EntityEventTrigger matches one Entity Event Fact by exact Entity ID and event name.
type EntityEventTrigger struct {
	EntityID  devices.EntityID
	EventName devices.EntityEventName
}

// SequenceStage requires the current State value to satisfy every comparison for ForSeconds.
type SequenceStage struct {
	EntityID    devices.EntityID
	Comparisons []ObservationComparison
	ForSeconds  int64
}

// Trigger is one identified concrete Trigger value.
type Trigger struct {
	ID   TriggerID
	Body TriggerBody
}

// TriggerBody describes one supported Trigger value.
//
//sumtype:decl
type TriggerBody interface{ isTriggerBody() }

func (ObservationTrigger) isTriggerBody() {}
func (EntityEventTrigger) isTriggerBody() {}
func (SequenceTrigger) isTriggerBody()    {}
func (CronTrigger) isTriggerBody()        {}

// EntityID reports the Entity this Trigger constrains, or empty for cron and sequences.
func (trigger Trigger) EntityID() devices.EntityID {
	switch body := trigger.Body.(type) {
	case CronTrigger, SequenceTrigger:
		return ""
	case ObservationTrigger:
		return body.EntityID
	case EntityEventTrigger:
		return body.EntityID
	default:
		return ""
	}
}

// ValidateTrigger rejects an impossible Trigger identity, family payload, or typed fields.
func ValidateTrigger(trigger Trigger) error {
	_, err := normalizeAutomationTriggerValue(trigger)
	return err
}

func validateTriggerFamily(trigger Trigger) error {
	if _, err := ParseTriggerID(string(trigger.ID)); err != nil {
		return err
	}
	switch body := trigger.Body.(type) {
	case ObservationTrigger:
		return validateObservationTrigger(body)
	case EntityEventTrigger:
		return validateEntityEventTrigger(body)
	case SequenceTrigger:
		return validateSequenceTrigger(body)
	case CronTrigger:
		return nil
	default:
		return invalid("trigger %q: unsupported body", trigger.ID)
	}
}
func validateObservationTrigger(trigger ObservationTrigger) error {
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return fmt.Errorf("%w: observation trigger entity: %w", ErrInvalidAutomation, err)
	}
	if len(trigger.Dispositions) == 0 || len(trigger.Dispositions) > automationDispositionMaxCount {
		return fmt.Errorf(
			"%w: observation trigger needs 1 to %d dispositions",
			ErrInvalidAutomation, automationDispositionMaxCount,
		)
	}
	seen := make(map[devices.ObservationDisposition]bool, len(trigger.Dispositions))
	for _, disposition := range trigger.Dispositions {
		if !acceptedObservationDisposition(disposition) {
			return fmt.Errorf(
				"%w: observation trigger disposition %q is not applied or unchanged",
				ErrInvalidAutomation, disposition,
			)
		}
		if seen[disposition] {
			return fmt.Errorf("%w: observation trigger dispositions must be unique", ErrInvalidAutomation)
		}
		seen[disposition] = true
	}
	if len(trigger.Comparisons) > automationComparisonMaxCount {
		return fmt.Errorf(
			"%w: observation trigger has more than %d comparisons",
			ErrInvalidAutomation, automationComparisonMaxCount,
		)
	}
	if len(trigger.PreviousComparisons) > automationComparisonMaxCount {
		return fmt.Errorf(
			"%w: observation trigger has more than %d previous comparisons",
			ErrInvalidAutomation, automationComparisonMaxCount,
		)
	}
	for _, comparison := range trigger.PreviousComparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return err
		}
	}
	for _, comparison := range trigger.Comparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return err
		}
	}
	return nil
}

func validateEntityEventTrigger(trigger EntityEventTrigger) error {
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return fmt.Errorf("%w: entity event trigger entity: %w", ErrInvalidAutomation, err)
	}
	if !subjectSlugPattern.MatchString(string(trigger.EventName)) {
		return fmt.Errorf("%w: entity event trigger name is not a subject-safe slug", ErrInvalidAutomation)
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
	if _, err := HeldStateDuration(stage.ForSeconds); err != nil {
		return "for_seconds", err
	}
	for _, comparison := range stage.Comparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return "comparisons", err
		}
	}
	return "", nil
}
