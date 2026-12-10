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
	// TriggerKindHeldBaseline starts an Automation after a reading stays beyond its Baseline for a duration.
	TriggerKindHeldBaseline TriggerKind = "held_baseline"
	// TriggerKindHeldAvailability starts an Automation after availability has matched for a duration.
	TriggerKindHeldAvailability TriggerKind = "held_availability"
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

// BaselineDirection names the side of the Baseline a reading must be on.
type BaselineDirection string

const (
	// BaselineAbove matches readings above the Baseline threshold.
	BaselineAbove BaselineDirection = "above"
	// BaselineBelow matches readings below the Baseline threshold.
	BaselineBelow BaselineDirection = "below"
)

// HeldBaselineTrigger matches while one numeric State field stays beyond its
// Baseline threshold for ForSeconds.
type HeldBaselineTrigger struct {
	EntityID   devices.EntityID
	Pointer    string // "" or a catalogued numeric field path
	Direction  BaselineDirection
	Deviations float64 // 2.0 to 10.0
	ForSeconds int64   // 1 to 2592000
}

// HeldAvailabilityTrigger matches while the Entity's effective availability
// status is one of Statuses for ForSeconds.
type HeldAvailabilityTrigger struct {
	EntityID   devices.EntityID
	Statuses   []devices.EntityAvailabilityStatus // 1 to 2 unique values
	ForSeconds int64                              // 1 to 2592000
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

func (ObservationTrigger) isTriggerBody()      {}
func (EntityEventTrigger) isTriggerBody()      {}
func (HeldStateTrigger) isTriggerBody()        {}
func (HeldBaselineTrigger) isTriggerBody()     {}
func (HeldAvailabilityTrigger) isTriggerBody() {}
func (CronTrigger) isTriggerBody()             {}

// EntityID reports the Entity this Trigger constrains, or empty for cron.
func (trigger Trigger) EntityID() devices.EntityID {
	switch body := trigger.Body.(type) {
	case CronTrigger:
		return ""
	case ObservationTrigger:
		return body.EntityID
	case EntityEventTrigger:
		return body.EntityID
	case HeldStateTrigger:
		return body.EntityID
	case HeldBaselineTrigger:
		return body.EntityID
	case HeldAvailabilityTrigger:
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
	case HeldBaselineTrigger:
		return validateHeldBaselineTrigger(body)
	case HeldAvailabilityTrigger:
		return validateHeldAvailabilityTrigger(body)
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
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return fmt.Errorf("%w: held state trigger entity: %w", ErrInvalidAutomation, err)
	}
	if len(trigger.Comparisons) < 1 || len(trigger.Comparisons) > automationComparisonMaxCount {
		return fmt.Errorf(
			"%w: held state trigger needs 1 to %d comparisons",
			ErrInvalidAutomation, automationComparisonMaxCount,
		)
	}
	if trigger.ForSeconds < 1 || trigger.ForSeconds > 2_592_000 {
		return fmt.Errorf("%w: held state duration must be between 1 and 2592000 seconds", ErrInvalidAutomation)
	}
	for _, comparison := range trigger.Comparisons {
		if err := ValidateObservationComparison(comparison); err != nil {
			return err
		}
	}
	return nil
}

func validateHeldAvailabilityTrigger(trigger HeldAvailabilityTrigger) error {
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return fmt.Errorf("%w: held availability trigger entity: %w", ErrInvalidAutomation, err)
	}
	if len(trigger.Statuses) < 1 || len(trigger.Statuses) > 2 {
		return fmt.Errorf("%w: held availability trigger needs 1 to 2 statuses", ErrInvalidAutomation)
	}
	seen := make(map[devices.EntityAvailabilityStatus]bool, len(trigger.Statuses))
	for _, status := range trigger.Statuses {
		if _, err := devices.ParseEntityAvailabilityStatus(string(status)); err != nil {
			return fmt.Errorf("%w: held availability status: %w", ErrInvalidAutomation, err)
		}
		if seen[status] {
			return fmt.Errorf("%w: held availability statuses must be unique", ErrInvalidAutomation)
		}
		seen[status] = true
	}
	if trigger.ForSeconds < 1 || trigger.ForSeconds > 2_592_000 {
		return fmt.Errorf(
			"%w: held availability duration must be between 1 and 2592000 seconds",
			ErrInvalidAutomation,
		)
	}
	return nil
}

func validateHeldBaselineTrigger(trigger HeldBaselineTrigger) error {
	if _, err := devices.ParseEntityID(string(trigger.EntityID)); err != nil {
		return fmt.Errorf("%w: held baseline trigger entity: %w", ErrInvalidAutomation, err)
	}
	if !validBaselinePointer(trigger.Pointer) {
		return fmt.Errorf(
			"%w: held baseline value_pointer must be empty or one lower-case catalogued field path",
			ErrInvalidAutomation,
		)
	}
	switch trigger.Direction {
	case BaselineAbove, BaselineBelow:
	default:
		return fmt.Errorf("%w: held baseline direction must be above or below", ErrInvalidAutomation)
	}
	if !isFinite(trigger.Deviations) || trigger.Deviations < 2 || trigger.Deviations > 10 {
		return fmt.Errorf("%w: held baseline deviations must be between 2 and 10", ErrInvalidAutomation)
	}
	if trigger.ForSeconds < 1 || trigger.ForSeconds > 2_592_000 {
		return fmt.Errorf(
			"%w: held baseline duration must be between 1 and 2592000 seconds",
			ErrInvalidAutomation,
		)
	}
	return nil
}
