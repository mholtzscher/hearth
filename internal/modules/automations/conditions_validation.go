package automations

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// NormalizeConditions validates one typed Condition tree and returns an owned copy of it.
func NormalizeConditions(root Condition) (Condition, error) {
	return newConditionTreeWalk().prepare(root, 1)
}

// RequiredConditionEntityIDs returns the sorted, deduplicated Entity IDs every
// entity_state leaf explicitly requests.
func RequiredConditionEntityIDs(root Condition) ([]devices.EntityID, error) {
	walk := newConditionTreeWalk()
	if _, err := walk.prepare(root, 1); err != nil {
		return nil, err
	}
	if len(walk.entityIDs) == 0 {
		return nil, nil
	}
	slices.Sort(walk.entityIDs)
	return slices.Compact(walk.entityIDs), nil
}

// requiredPreparedConditionEntityIDs collects references across prepared roots,
// checking only the shapes needed for safe traversal and evaluation. Definition
// preparation still owns IDs, operands, and references.
func requiredPreparedConditionEntityIDs(roots ...Condition) ([]devices.EntityID, error) {
	ids := make([]devices.EntityID, 0)
	seen := make(map[devices.EntityID]bool)
	for _, root := range roots {
		if err := collectPreparedConditionEntityIDs(root, 1, seen, &ids); err != nil {
			return nil, err
		}
	}
	slices.Sort(ids)
	return ids, nil
}

func collectPreparedConditionEntityIDs(
	root Condition,
	depth int,
	seen map[devices.EntityID]bool,
	ids *[]devices.EntityID,
) error {
	// Bound recursion even if a supposedly prepared tree contains a cycle.
	if depth > automationConditionMaxDepth {
		return invalid("prepared Condition exceeds traversal depth")
	}
	switch body := root.Body.(type) {
	case ExpressionCondition, DateTimeCondition:
	case EntityStateCondition:
		if !seen[body.EntityID] {
			seen[body.EntityID] = true
			*ids = append(*ids, body.EntityID)
		}
	case TriggerCondition:
		if len(body.TriggerIDs) == 0 {
			return invalid("prepared Trigger Condition has no predicate")
		}
	case NotCondition:
		return collectPreparedConditionEntityIDs(body.Child, depth+1, seen, ids)
	case AllCondition:
		return collectPreparedGroupEntityIDs(body.Children, depth, seen, ids)
	case AnyCondition:
		return collectPreparedGroupEntityIDs(body.Children, depth, seen, ids)
	default:
		return invalid("prepared Condition has an impossible body")
	}
	return nil
}

func collectPreparedGroupEntityIDs(
	children []Condition,
	depth int,
	seen map[devices.EntityID]bool,
	ids *[]devices.EntityID,
) error {
	if len(children) == 0 {
		return invalid("prepared Condition group has no children")
	}
	for _, child := range children {
		if err := collectPreparedConditionEntityIDs(child, depth+1, seen, ids); err != nil {
			return err
		}
	}
	return nil
}

// conditionTreeWalk prepares one owned tree while collecting node IDs, entity
// IDs, and the node count. Depth and node-count bounds keep copying safe;
// freely constructed Go trees may contain cycles or shared payloads.
type conditionTreeWalk struct {
	allowTrigger bool
	triggerIDs   map[TriggerID]bool
	ids          map[ConditionID]struct{}
	entityIDs    []devices.EntityID
	nodes        int
}

func newConditionTreeWalk() *conditionTreeWalk {
	return &conditionTreeWalk{
		ids: map[ConditionID]struct{}{},
	}
}

// validateAutomationConditionTree validates one typed tree through the same
// bounded preparation used by normalization.
func validateAutomationConditionTree(root Condition) error {
	_, err := newConditionTreeWalk().prepare(root, 1)
	return err
}

// prepare validates and copies one node and its descendants, retaining prepared
// expression bindings in the owned result. depth is 1 for the root.
func (walk *conditionTreeWalk) prepare(node Condition, depth int) (Condition, error) {
	prepared, err := walk.prepareNode(node, depth)
	if err != nil {
		if _, located := errors.AsType[*conditionPreparationError](err); !located {
			id := node.ID
			if !subjectSlugPattern.MatchString(string(id)) {
				id = ""
			}
			err = &conditionPreparationError{id: id, cause: err}
		}
	}
	return prepared, err
}

func (walk *conditionTreeWalk) prepareNode(node Condition, depth int) (Condition, error) {
	if depth > automationConditionMaxDepth {
		return Condition{}, invalid("condition %q: tree exceeds the maximum depth", node.ID)
	}
	walk.nodes++
	if walk.nodes > automationConditionMaxNodes {
		return Condition{}, invalid("condition %q: tree exceeds the maximum node count", node.ID)
	}
	if !subjectSlugPattern.MatchString(string(node.ID)) {
		return Condition{}, fmt.Errorf("%w: condition ID %q is not a subject-safe slug", ErrInvalidAutomation, node.ID)
	}
	if _, duplicate := walk.ids[node.ID]; duplicate {
		return Condition{}, invalid("condition %q: condition IDs must be unique within a tree", node.ID)
	}
	walk.ids[node.ID] = struct{}{}
	prepared := Condition{ID: node.ID}
	switch body := node.Body.(type) {
	case ExpressionCondition:
		condition, err := walk.prepareExpression(body)
		if err != nil {
			return Condition{}, err
		}
		prepared.Body = condition
	case EntityStateCondition:
		if err := validateEntityStateConditionValue(body); err != nil {
			return Condition{}, err
		}
		walk.entityIDs = append(walk.entityIDs, body.EntityID)
		prepared.Body = cloneEntityStateCondition(body)
	case DateTimeCondition:
		if err := body.validate(); err != nil {
			return Condition{}, err
		}
		prepared.Body = body.clone()
	case TriggerCondition:
		if err := walk.visitTrigger(node.ID, body); err != nil {
			return Condition{}, err
		}
		prepared.Body = TriggerCondition{TriggerIDs: slices.Clone(body.TriggerIDs)}
	case AllCondition:
		children, err := walk.prepareGroup(node.ID, body.Children, depth)
		if err != nil {
			return Condition{}, err
		}
		prepared.Body = AllCondition{Children: children}
	case AnyCondition:
		children, err := walk.prepareGroup(node.ID, body.Children, depth)
		if err != nil {
			return Condition{}, err
		}
		prepared.Body = AnyCondition{Children: children}
	case NotCondition:
		child, err := walk.prepare(body.Child, depth+1)
		if err != nil {
			return Condition{}, bindingAt(err, "child")
		}
		prepared.Body = NotCondition{Child: child}
	default:
		return Condition{}, invalid("condition %q: unsupported body", node.ID)
	}
	return prepared, nil
}

func (walk *conditionTreeWalk) prepareExpression(condition ExpressionCondition) (ExpressionCondition, error) {
	if !walk.allowTrigger {
		return ExpressionCondition{}, invalid("expression Conditions are invalid at admission")
	}
	if _, ok := condition.Value.Body.(ExpressionValue); !ok {
		return ExpressionCondition{}, invalid("expression Condition requires Expr source")
	}
	binding, err := normalizeValueBinding(condition.Value)
	if err != nil {
		return ExpressionCondition{}, bindingAt(err, "expr")
	}
	return ExpressionCondition{Value: binding}, nil
}

func (walk *conditionTreeWalk) prepareGroup(id ConditionID, children []Condition, depth int) ([]Condition, error) {
	if len(children) == 0 {
		return nil, invalid("condition %q: all/any requires a nonempty children array", id)
	}
	prepared := make([]Condition, 0, min(len(children), automationConditionMaxNodes))
	for index := range children {
		child, err := walk.prepare(children[index], depth+1)
		if err != nil {
			return nil, bindingAt(err, fmt.Sprintf("children/%d", index))
		}
		prepared = append(prepared, child)
	}
	return prepared, nil
}

func (walk *conditionTreeWalk) visitTrigger(id ConditionID, body TriggerCondition) error {
	if !walk.allowTrigger {
		return invalid("condition %q: trigger Conditions are invalid at admission", id)
	}
	if len(body.TriggerIDs) < 1 || len(body.TriggerIDs) > automationTriggerMaxCount {
		return invalid("condition %q: trigger_ids requires 1 to 32 IDs", id)
	}
	seen := make(map[TriggerID]bool)
	for _, triggerID := range body.TriggerIDs {
		if !subjectSlugPattern.MatchString(string(triggerID)) || seen[triggerID] || !walk.triggerIDs[triggerID] {
			return invalid("condition %q: trigger IDs must be unique references in this definition", id)
		}
		seen[triggerID] = true
	}
	return nil
}

// validateEntityStateConditionValue checks one leaf's Entity, pointer, operator,
// operand, and evidence age bound.
func validateEntityStateConditionValue(condition EntityStateCondition) error {
	if _, err := devices.ParseEntityID(string(condition.EntityID)); err != nil {
		return fmt.Errorf("%w: condition entity: %w", ErrInvalidAutomation, err)
	}
	if err := validateConditionComparison(condition.Pointer, condition.Operator, condition.Operand); err != nil {
		return err
	}
	if condition.MaxAgeSeconds != nil {
		age := *condition.MaxAgeSeconds
		if age < 1 || age > automationConditionMaxAgeSeconds {
			return fmt.Errorf(
				"%w: max_age_seconds must be between 1 and %d",
				ErrInvalidAutomation, automationConditionMaxAgeSeconds,
			)
		}
	}
	return nil
}

func cloneEntityStateCondition(condition EntityStateCondition) EntityStateCondition {
	cloned := condition
	cloned.Operand = append(json.RawMessage(nil), condition.Operand...)
	if condition.MaxAgeSeconds != nil {
		age := *condition.MaxAgeSeconds
		cloned.MaxAgeSeconds = &age
	}
	return cloned
}
