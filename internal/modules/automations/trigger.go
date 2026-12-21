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
	// TriggerKindHeldState starts an Automation after State has matched for a duration.
	TriggerKindHeldState TriggerKind = "held_state"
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

// HeldStateTrigger matches the current State value while it remains equal to
// every configured comparison for ForSeconds.
type HeldStateTrigger struct {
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
func (HeldStateTrigger) isTriggerBody()   {}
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
	case HeldStateTrigger:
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
	case HeldStateTrigger:
		return validateHeldStateTrigger(body)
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

func validateHeldStateTrigger(trigger HeldStateTrigger) error {
	_, err := validateHeldStateFields(trigger)
	return err
}

const heldStateEntityIDField = "entity_id"

func validateHeldStateFields(trigger HeldStateTrigger) (string, error) {
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return heldStateEntityIDField, fmt.Errorf("%w: held state trigger entity: %w", ErrInvalidAutomation, err)
	}
	if len(trigger.Comparisons) < 1 || len(trigger.Comparisons) > automationComparisonMaxCount {
		return "comparisons", fmt.Errorf(
			"%w: held state trigger needs 1 to %d comparisons",
			ErrInvalidAutomation, automationComparisonMaxCount,
		)
	}
	if trigger.ForSeconds < 1 || trigger.ForSeconds > 2_592_000 {
		return "for_seconds", fmt.Errorf(
			"%w: held state duration must be between 1 and 2592000 seconds",
			ErrInvalidAutomation,
		)
	}
	for _, comparison := range trigger.Comparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return "comparisons", err
		}
	}
	return "", nil
}
