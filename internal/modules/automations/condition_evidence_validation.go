package automations

import (
	"encoding/json"
	"slices"
	"strings"
	"time"
	"unicode"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// One decision uses the same household clock for every leaf and Choose alternative.
type decisionClock struct {
	zone   string
	offset int
}

func validateConditionEvaluationShape(evaluation ConditionEvaluation) error {
	var clock decisionClock
	return clock.validateEvaluation(evaluation)
}

func (clock *decisionClock) validateEvaluation(evaluation ConditionEvaluation) error {
	if evaluation.EvaluatedAt.IsZero() || !validConditionResult(evaluation.Result) ||
		len(evaluation.Nodes) < 1 || len(evaluation.Nodes) > automationConditionMaxNodes {
		return invalid("Condition evaluation requires bounded leaf evidence, a result, and time")
	}
	seen := make(map[ConditionID]bool)
	for _, node := range evaluation.Nodes {
		if !subjectSlugPattern.MatchString(string(node.ID)) || seen[node.ID] || !validConditionResult(node.Result()) {
			return invalid("Condition evaluation has invalid or duplicate leaf identities or results")
		}
		seen[node.ID] = true
		if err := clock.validateLeaf(node, evaluation.EvaluatedAt); err != nil {
			return err
		}
	}
	return nil
}

func validConditionResult(result ConditionResult) bool {
	return result == ConditionTrue || result == ConditionFalse || result == ConditionUnknown
}

// Use the recorded offset, independent of later timezone configuration or rule changes.
func (evidence DateTimeEvidence) localAt(at time.Time) (time.Time, bool) {
	if evidence.OffsetSeconds <= -86400 || evidence.OffsetSeconds >= 86400 {
		return time.Time{}, false
	}
	return at.UTC().Add(time.Duration(evidence.OffsetSeconds) * time.Second), true
}

func (clock *decisionClock) validateLeaf(node ConditionNodeResult, at time.Time) error {
	switch evidence := node.Evidence.(type) {
	case DateTimeEvidence:
		return clock.validateReading(evidence, at)
	case ExpressionMatchEvidence:
		return nil
	case TriggerMatchEvidence:
		return validateTriggerLeafShape(evidence)
	case KnownStateEvidence:
		if evidence.SelectedValue == nil {
			return invalid("known State requires selection")
		}
		if err := validateObservationEvidence(evidence.Observation); err != nil {
			return err
		}
		return validateSelectedValue(evidence.SelectedValue)
	case UnknownStateEvidence:
		if evidence.Observation != nil {
			if err := validateObservationEvidence(*evidence.Observation); err != nil {
				return err
			}
		}
		if err := validateSelectedValue(evidence.SelectedValue); err != nil {
			return err
		}
		if !stateUnknownHasValidShape(evidence) {
			return invalid("State unknown reason disagrees with evidence shape")
		}
		return nil
	default:
		return invalid("unsupported Condition evidence representation")
	}
}

func (clock *decisionClock) validateReading(evidence DateTimeEvidence, at time.Time) error {
	if evidence.Timezone == "" || strings.IndexFunc(evidence.Timezone, unicode.IsSpace) >= 0 {
		return invalid("date_time timezone must be nonempty and contain no whitespace")
	}
	local, validOffset := evidence.localAt(at)
	if !validOffset || local.Year() < 1 || local.Year() > 9999 ||
		evidence.LocalTime != local.Format(localMinuteLayout) {
		return invalid("date_time reading disagrees with its timezone, instant or offset")
	}
	if clock.zone != "" && (clock.zone != evidence.Timezone || clock.offset != evidence.OffsetSeconds) {
		return invalid("date_time leaves disagree on household timezone or offset")
	}
	clock.zone, clock.offset = evidence.Timezone, evidence.OffsetSeconds
	return nil
}

func validateTriggerLeafShape(evidence TriggerMatchEvidence) error {
	ids := evidence.MatchedTriggerIDs
	if len(ids) > automationTriggerMaxCount {
		return invalid("Trigger intersection exceeds bound")
	}
	seen := make(map[TriggerID]bool)
	for _, id := range ids {
		if !subjectSlugPattern.MatchString(string(id)) || seen[id] {
			return invalid("Trigger evidence IDs must be valid and unique")
		}
		seen[id] = true
	}
	return nil
}

func validateObservationEvidence(observation ObservationEvidence) error {
	if _, err := devices.ParseObservationID(string(observation.ObservationID)); err != nil {
		return invalid("State leaf Observation identity is invalid")
	}
	if observation.ObservedAt.IsZero() {
		return invalid("State leaf Observation time is zero")
	}
	return nil
}

func validateSelectedValue(value json.RawMessage) error {
	if value != nil {
		if _, err := decodeJSONValue(value); err != nil {
			return invalid("State leaf selection must be exactly one JSON value")
		}
	}
	return nil
}

func stateUnknownHasValidShape(evidence UnknownStateEvidence) bool {
	switch evidence.Reason {
	case ConditionUnknownEntityMissing, ConditionUnknownStateMissing:
		return evidence.SelectedValue == nil && evidence.Observation == nil
	case ConditionUnknownPointerMissing:
		return evidence.SelectedValue == nil && evidence.Observation != nil
	case ConditionUnknownTypeMismatch:
		return evidence.SelectedValue != nil && evidence.Observation != nil
	case ConditionUnknownEvidenceInFuture, ConditionUnknownEvidenceExpired:
		return evidence.Observation != nil
	default:
		return false
	}
}

// Root composition uses recorded leaf results, not current State or another
// evaluation. Every leaf must occur exactly once in immutable pre-order.
// Admission passes nil; branches supply a match set even when it is empty.
func validateConditionRootEvidence(root Condition, evaluation ConditionEvaluation, matched map[TriggerID]bool) error {
	position := 0
	result, err := composeConditionEvidence(root, evaluation, &position, matched)
	if err != nil {
		return err
	}
	if position != len(evaluation.Nodes) || result != evaluation.Result {
		return invalid("Condition root result or leaf count disagrees with immutable Condition composition")
	}
	return nil
}

func composeConditionEvidence(
	root Condition,
	evaluation ConditionEvaluation,
	position *int,
	matched map[TriggerID]bool,
) (ConditionResult, error) {
	switch body := root.Body.(type) {
	case AllCondition:
		return composeConditionGroup(body.Children, ConditionAll, evaluation, position, matched)
	case AnyCondition:
		return composeConditionGroup(body.Children, ConditionAny, evaluation, position, matched)
	case NotCondition:
		result, err := composeConditionEvidence(body.Child, evaluation, position, matched)
		return negateConditionResult(result), err
	case DateTimeCondition, ExpressionCondition, EntityStateCondition, TriggerCondition:
		if *position >= len(evaluation.Nodes) || evaluation.Nodes[*position].ID != root.ID {
			return "", invalid("Condition evaluation omits or misorders immutable leaf evidence")
		}
		node := evaluation.Nodes[*position]
		*position++
		return node.Result(), validateLeafPredicate(root, node, evaluation, matched)
	default:
		return "", invalid("unknown immutable Condition body")
	}
}

func validateLeafPredicate(
	root Condition,
	node ConditionNodeResult,
	evaluation ConditionEvaluation,
	matched map[TriggerID]bool,
) error {
	switch body := root.Body.(type) {
	case DateTimeCondition:
		evidence, ok := node.Evidence.(DateTimeEvidence)
		local, validOffset := evidence.localAt(evaluation.EvaluatedAt)
		if !ok || !validOffset || evidence.Matched != body.matches(local) {
			return invalid("date_time evidence differs from immutable predicate")
		}
	case ExpressionCondition:
		if _, ok := node.Evidence.(ExpressionMatchEvidence); !ok || matched == nil {
			return invalid("expression evidence differs from immutable predicate")
		}
	case TriggerCondition:
		evidence, ok := node.Evidence.(TriggerMatchEvidence)
		intersection := make([]TriggerID, 0)
		for _, id := range body.TriggerIDs {
			if matched[id] {
				intersection = append(intersection, id)
			}
		}
		if !ok || matched == nil || !slices.Equal(intersection, evidence.MatchedTriggerIDs) {
			return invalid("Trigger evidence differs from exact configured-order Run intersection")
		}
	case EntityStateCondition:
		return validateStateEvidencePredicate(body, node, evaluation)
	case AllCondition, AnyCondition, NotCondition:
		return invalid("Condition groups cannot have leaf evidence")
	default:
		return invalid("unknown immutable Condition body")
	}
	return nil
}

func validateStateEvidencePredicate(
	predicate EntityStateCondition,
	node ConditionNodeResult,
	evaluation ConditionEvaluation,
) error {
	var observation *ObservationEvidence
	var selection []byte
	var reason ConditionUnknownReason
	switch evidence := node.Evidence.(type) {
	case KnownStateEvidence:
		observation, selection = &evidence.Observation, evidence.SelectedValue
	case UnknownStateEvidence:
		observation, selection, reason = evidence.Observation, evidence.SelectedValue, evidence.Reason
	case TriggerMatchEvidence, ExpressionMatchEvidence, DateTimeEvidence:
		return invalid("non-State evidence cannot belong to State predicate")
	default:
		return invalid("unsupported State evidence representation")
	}
	if observation == nil {
		// Missing Entity or State was shape-checked.
		return nil
	}
	if predicate.Pointer == "" && selection == nil {
		return invalid("whole-State pointer cannot omit its selection")
	}
	ageReason, bounded := boundedEvidenceUnknownReason(predicate, observation.ObservedAt, evaluation.EvaluatedAt)
	if bounded {
		if reason != ageReason {
			return invalid("State leaf evidence age disagrees with immutable predicate")
		}
		return nil
	}
	if reason == ConditionUnknownEvidenceExpired || reason == ConditionUnknownEvidenceInFuture {
		return invalid("State leaf evidence age reason does not apply to immutable predicate")
	}
	if selection == nil {
		return nil
	}
	selected, err := decodeJSONValue(selection)
	if err != nil {
		return invalid("State leaf selection is malformed")
	}
	operand, err := decodeJSONValue(predicate.Operand)
	if err != nil {
		return invalid("immutable State predicate operand is malformed")
	}
	compatible := conditionComparisonCompatible(predicate.Operator, selected, operand)
	typeMismatch := reason == ConditionUnknownTypeMismatch
	if compatible == typeMismatch {
		return invalid("State leaf type evidence disagrees with immutable predicate")
	}
	return nil
}

func composeConditionGroup(
	children []Condition,
	kind ConditionKind,
	evaluation ConditionEvaluation,
	position *int,
	matched map[TriggerID]bool,
) (ConditionResult, error) {
	results := make([]ConditionResult, 0, len(children))
	for _, child := range children {
		result, err := composeConditionEvidence(child, evaluation, position, matched)
		if err != nil {
			return "", err
		}
		results = append(results, result)
	}
	return combineConditionGroup(kind, results), nil
}
