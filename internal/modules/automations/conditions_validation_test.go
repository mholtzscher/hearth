package automations_test

import (
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type unsupportedConditionBody struct{ automations.ConditionBody }

func TestAutomationConditionTreeBounds(t *testing.T) {
	t.Parallel()
	if _, err := automations.NormalizeConditions(notChain(7)); err != nil {
		t.Fatalf("depth 8 tree: %v", err)
	}
	if _, err := automations.NormalizeConditions(
		notChain(8),
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("depth 9 tree error = %v, want ErrInvalidAutomation", err)
	}
	if _, err := automations.NormalizeConditions(wideGroup(63)); err != nil {
		t.Fatalf("64 node tree: %v", err)
	}
	if _, err := automations.NormalizeConditions(
		wideGroup(64),
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("65 node tree error = %v, want ErrInvalidAutomation", err)
	}
}

// notChain returns a not chain with count not nodes plus one leaf.
func notChain(count int) automations.Condition {
	node := conditionLeaf(
		fmt.Sprintf("leaf-%d", count),
		conditionEntity(1),
		"",
		automations.ComparisonEqual,
		"true",
		nil,
	)
	for level := count - 1; level >= 0; level-- {
		node = conditionNot(fmt.Sprintf("not-%d", level), node)
	}
	return node
}

// wideGroup returns one all group with count leaf children.
func wideGroup(count int) automations.Condition {
	children := make([]automations.Condition, 0, count)
	for index := range count {
		children = append(children, conditionLeaf(
			fmt.Sprintf("leaf-%d", index), conditionEntity(1), "", automations.ComparisonEqual, "true", nil,
		))
	}
	return automations.Condition{ID: "root", Body: automations.AllCondition{Children: children}}
}

// Typed validation rejects cycles and shared payloads before recursing without
// bound, plus duplicate IDs, unsupported payloads, invalid pointers, operands,
// and age bounds.
func TestAutomationConditionTreeRejectsInvalidTypedTrees(t *testing.T) {
	t.Parallel()
	leaf := conditionLeaf("leaf", conditionEntity(1), "", automations.ComparisonEqual, "true", nil)

	selfChildren := make([]automations.Condition, 1)
	selfCycle := automations.Condition{
		ID: "self",
		Body: automations.NotCondition{
			Child: automations.Condition{ID: "group", Body: automations.AllCondition{Children: selfChildren}},
		},
	}
	selfChildren[0] = selfCycle

	children := make([]automations.Condition, 1)
	sliceCycle := automations.Condition{ID: "root", Body: automations.AllCondition{Children: children}}
	children[0] = sliceCycle

	shared := []automations.Condition{leaf}
	aliased := automations.Condition{ID: "root", Body: automations.AllCondition{Children: []automations.Condition{
		{ID: "left", Body: automations.AnyCondition{Children: shared}},
		{ID: "right", Body: automations.AnyCondition{Children: shared}},
	}}}

	duplicate := conditionGroup(automations.ConditionAll,
		conditionLeaf("dup", conditionEntity(1), "", automations.ComparisonEqual, "true", nil),
		conditionLeaf("dup", conditionEntity(2), "", automations.ComparisonEqual, "true", nil),
	)
	emptyGroup := conditionGroup(automations.ConditionAny)
	pointerNot := automations.Condition{ID: "root", Body: &automations.NotCondition{Child: leaf}}
	state := leaf.Body.(automations.EntityStateCondition)
	pointerState := automations.Condition{ID: "root", Body: &state}
	cases := []struct {
		name string
		root automations.Condition
	}{
		{"nil body", automations.Condition{ID: "nil"}},
		{"typed nil body", automations.Condition{ID: "typed-nil", Body: (*automations.EntityStateCondition)(nil)}},
		{"foreign body", automations.Condition{ID: "foreign", Body: unsupportedConditionBody{}}},
		{"child cycle", selfCycle},
		{"slice cycle", sliceCycle},
		{"shared children payload", aliased},
		{"duplicate IDs", duplicate},
		{"empty group", emptyGroup},
		{"pointer Not", pointerNot},
		{"pointer State", pointerState},
		{
			"non-slug ID",
			automations.Condition{ID: "Root", Body: automations.NotCondition{Child: leaf}},
		},
		{
			"pointer too long",
			conditionLeaf(
				"leaf",
				conditionEntity(1),
				"/"+string(make([]byte, 256)),
				automations.ComparisonEqual,
				"true",
				nil,
			),
		},
		{
			"pointer without slash",
			conditionLeaf("leaf", conditionEntity(1), "a", automations.ComparisonEqual, "true", nil),
		},
		{
			"unknown operator",
			conditionLeaf("leaf", conditionEntity(1), "", automations.ComparisonOperator("like"), "true", nil),
		},
		{
			"ordering operand not numeric",
			conditionLeaf("leaf", conditionEntity(1), "", automations.ComparisonLessThan, `"1"`, nil),
		},
		{
			"age below minimum",
			conditionLeaf("leaf", conditionEntity(1), "", automations.ComparisonEqual, "true", conditionAge(0)),
		},
		{
			"age above maximum",
			conditionLeaf("leaf", conditionEntity(1), "", automations.ComparisonEqual, "true", conditionAge(2_592_001)),
		},
		{
			"nil operand",
			automations.Condition{ID: "leaf", Body: automations.EntityStateCondition{
				EntityID: conditionEntity(1), Operator: automations.ComparisonEqual,
			}},
		},
	}
	for _, testCase := range cases {
		if _, err := automations.NormalizeConditions(
			testCase.root,
		); !errors.Is(
			err,
			automations.ErrInvalidAutomation,
		) {
			t.Errorf("%s: error = %v, want ErrInvalidAutomation", testCase.name, err)
		}
	}
	// Age boundaries are inclusive on both ends.
	for _, seconds := range []int64{1, 2_592_000} {
		bounded := conditionLeaf(
			"leaf",
			conditionEntity(1),
			"",
			automations.ComparisonEqual,
			"true",
			conditionAge(seconds),
		)
		if _, err := automations.NormalizeConditions(bounded); err != nil {
			t.Errorf("age %d: %v", seconds, err)
		}
	}
}

// Normalization returns owned copies, so neither caller mutation nor pointer or
// byte aliasing can change the normalized tree.
func TestNormalizeAutomationConditionsReturnsOwnedCopy(t *testing.T) {
	t.Parallel()
	operand := json.RawMessage(`{"a":1}`)
	age := conditionAge(60)
	children := []automations.Condition{
		{ID: "leaf", Body: automations.EntityStateCondition{
			EntityID: conditionEntity(1), Operator: automations.ComparisonEqual,
			Operand: operand, MaxAgeSeconds: age,
		}},
	}
	input := conditionGroup(automations.ConditionAll, children...)
	normalized, err := automations.NormalizeConditions(input)
	if err != nil {
		t.Fatal(err)
	}
	operand[0] = '['
	copied := normalized.Body.(automations.AllCondition).Children
	state := copied[0].Body.(automations.EntityStateCondition)
	if string(state.Operand) != `{"a":1}` || state.EntityID != conditionEntity(1) ||
		state.MaxAgeSeconds == nil || *state.MaxAgeSeconds != 60 {
		t.Fatalf("normalized State = %#v", state)
	}
	copied[0].ID = "mutated"
	*state.MaxAgeSeconds = 10
	if children[0].ID != "leaf" || *age != 60 {
		t.Fatalf("normalization shared storage: original ID = %q, age = %d", children[0].ID, *age)
	}
}

// Fixed groups preserve double negation and child permutation, and
// normalization is idempotent over representative valid trees. Each fixture
// pairs one comparison style per leaf with one snapshot coverage outcome so
// the results span true, false, and unknown without random generation.

func TestRequiredConditionEntityIDsAreSortedAndDeduplicated(t *testing.T) {
	t.Parallel()
	tree := conditionGroup(
		automations.ConditionAll,
		conditionLeaf("b", conditionEntity(3), "", automations.ComparisonEqual, "true", nil),
		conditionLeaf("a", conditionEntity(1), "", automations.ComparisonEqual, "true", nil),
		conditionLeaf("c", conditionEntity(1), "", automations.ComparisonEqual, "true", nil),
	)
	ids, err := automations.RequiredConditionEntityIDs(tree)
	if err != nil {
		t.Fatal(err)
	}
	want := []devices.EntityID{conditionEntity(1), conditionEntity(3)}
	if !slices.Equal(ids, want) {
		t.Fatalf("required IDs = %v, want %v", ids, want)
	}
	malformed := conditionGroup(automations.ConditionAll)
	if _, err = automations.RequiredConditionEntityIDs(malformed); !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("malformed tree error = %v, want ErrInvalidAutomation", err)
	}
}
