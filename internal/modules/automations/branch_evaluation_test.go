//nolint:testpackage // Verify the private evaluator's typed-error contract without a test-only public wrapper.
package automations

import (
	"context"
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// The pure helper's operational error retains a decision and its typed error.
// This contract is distinct from the executor's persisted failure assertion.
func TestPreparedBranchEvaluationReturnsTypedErrorAndCompletedPrefix(t *testing.T) {
	t.Parallel()
	entity := devices.EntityID("ent_01950000-0000-7000-8000-000000000001")
	command := Step{
		ID: "command",
		Body: CommandStep{
			EntityID:      entity,
			OperationName: devices.OperationNameSet,
			Parameters:    ValueBinding{Body: LiteralValue{Value: []byte(`{"value":true}`)}},
		},
	}
	definition, err := NormalizeDefinition(
		Definition{
			Name: "Evaluation",
			Triggers: []Trigger{{ID: "button", Body: ObservationTrigger{
				EntityID:     entity,
				Dispositions: []devices.ObservationDisposition{devices.DispositionApplied},
				Comparisons: []ObservationComparison{
					{Pointer: "", Operator: ComparisonEqual, Operand: []byte("true")},
				},
			}}},
			Steps: []Step{{ID: "route", Body: ChooseStep{Branches: []ChooseBranch{
				{
					ID:         "first",
					Conditions: Condition{ID: "source", Body: TriggerCondition{TriggerIDs: []TriggerID{"button"}}},
					Steps:      []Step{command},
				},
				{
					ID: "second",
					Conditions: Condition{ID: "state", Body: EntityStateCondition{
						EntityID: entity,
						Pointer:  "",
						Operator: ComparisonEqual,
						Operand:  []byte("true"),
					}},
					Steps: []Step{
						{
							ID: "other",
							Body: CommandStep{
								EntityID:      entity,
								OperationName: devices.OperationNameSet,
								Parameters:    ValueBinding{Body: LiteralValue{Value: []byte(`{"value":false}`)}},
							},
						},
					},
				},
			}}}},
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	roots, err := branchRoots(definition.Steps[0])
	if err != nil {
		t.Fatal(err)
	}
	ids, err := requiredPreparedConditionEntityIDs(roots...)
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, 10, 3, 12, 0, 0, 0, time.UTC)
	for _, covered := range []bool{false, true} {
		snapshot := devices.EntityStateSnapshot{Entries: make(map[devices.EntityID]devices.EntityStateSnapshotEntry)}
		if covered {
			snapshot.Entries[entity] = devices.EntityStateSnapshotEntry{
				EntityID: entity,
				Exists:   true,
				State:    &devices.State{Value: []byte("{")},
			}
		}
		decision, evaluationErr := evaluateBranch(definition.Steps[0], roots, ids, nil, snapshot, at, time.UTC, nil)
		if decision.Outcome() != BranchError || decision.FailureCode() == nil || evaluationErr == nil {
			t.Fatalf("decision = %#v, error = %v", decision, evaluationErr)
		}
		prefix := decision.Body.(ChooseDecision).Result.(ChooseError).Evaluations
		if covered {
			if !errors.Is(evaluationErr, devices.ErrEntityStateSnapshotCorrupt) || len(prefix) != 1 ||
				prefix[0].Evaluation.Result != ConditionFalse {
				t.Fatalf("corrupt result = %#v, %v", decision, evaluationErr)
			}
		} else {
			missing, ok := errors.AsType[*ConditionSnapshotRequiredError](evaluationErr)
			if !ok || len(missing.RequiredEntityIDs) != 1 || missing.RequiredEntityIDs[0] != entity ||
				len(prefix) != 0 {
				t.Fatalf("coverage result = %#v, %v", decision, evaluationErr)
			}
		}
	}
}

func TestReachedBranchMalformedStepsReturnNoDecision(t *testing.T) {
	t.Parallel()
	t.Run("missing if payload", func(t *testing.T) {
		t.Parallel()
		service := &Service{}
		decision, err := service.evaluateReachedBranch(
			context.Background(),
			Run{},
			Step{ID: "invalid", Body: nil},
			&runValues{},
		)
		if !errors.Is(err, ErrInvalidAutomation) || decision.StepID != "" || decision.Outcome() != "" {
			t.Fatalf("invalid prepared shape = %#v, %v", decision, err)
		}
	})
	children := make([]Condition, 1)
	cycle := Condition{ID: "cycle", Body: AllCondition{Children: children}}
	children[0] = cycle
	for _, root := range []Condition{
		{ID: "state", Body: nil},
		{ID: "not", Body: NotCondition{Child: Condition{}}},
		{ID: "trigger", Body: TriggerCondition{}},
		{ID: "empty", Body: AnyCondition{Children: nil}},
		cycle,
		{ID: "nested-any", Body: AnyCondition{Children: []Condition{{ID: "leaf", Body: nil}}}},
		{ID: "nested", Body: AllCondition{Children: []Condition{{ID: "state", Body: nil}}}},
	} {
		t.Run(string(root.ID), func(t *testing.T) {
			t.Parallel()
			// Even a later Choose root must be safe before the first root selects.
			command := Step{
				ID: "first-command",
				Body: CommandStep{
					EntityID:      "ent_01950000-0000-7000-8000-000000000001",
					OperationName: devices.OperationNameSet,
					Parameters:    ValueBinding{Body: LiteralValue{Value: []byte(`{"value":true}`)}},
				},
			}
			other := command
			other.ID = "second-command"
			step := Step{ID: "route", Body: ChooseStep{Branches: []ChooseBranch{
				{
					ID:         "first",
					Conditions: Condition{ID: "source", Body: TriggerCondition{TriggerIDs: []TriggerID{"button"}}},
					Steps:      []Step{command},
				},
				{ID: "malformed", Conditions: root, Steps: []Step{other}},
			}}}
			service := &Service{}
			decision, err := service.evaluateReachedBranch(
				context.Background(),
				Run{MatchedTriggerIDs: []TriggerID{"button"}},
				step,
				&runValues{},
			)
			if !errors.Is(err, ErrInvalidAutomation) || !reflect.DeepEqual(decision, BranchDecision{}) {
				t.Fatalf("malformed prepared root returned decision %#v, error %v", decision, err)
			}
		})
	}
}

func TestDateTimeDailyAlternativeAndNestedChoose(t *testing.T) {
	t.Parallel()
	evening := Condition{ID: "evening", Body: DateTimeCondition{Time: &DateTimeRange{"15:00", "21:00"}}}
	daily := Condition{ID: "daily-match", Body: TriggerCondition{TriggerIDs: []TriggerID{"daily"}}}
	anyOf := Condition{ID: "either", Body: AnyCondition{Children: []Condition{daily, evening}}}
	season := Condition{ID: "season", Body: DateTimeCondition{Annual: &DateTimeRange{"12-01", "01-06"}}}
	guarded := Condition{ID: "guarded", Body: AllCondition{Children: []Condition{season, anyOf}}}
	choose := Step{ID: "select", Body: ChooseStep{Branches: []ChooseBranch{
		{ID: "winter", Conditions: guarded, Steps: []Step{{ID: "wait", Body: DelayStep{DurationMS: 1}}}},
		{ID: "other", Conditions: Condition{ID: "outside", Body: NotCondition{Child: evening}},
			Steps: []Step{{ID: "pause", Body: DelayStep{DurationMS: 1}}}},
	}}}
	definition, err := NormalizeDefinition(Definition{
		Name:     "Seasonal",
		Triggers: []Trigger{{ID: "daily", Body: CronTrigger{Expression: "0 12 * * *"}}},
		Steps:    []Step{{ID: "gate", Body: IfStep{Conditions: anyOf, Then: []Step{choose}}}},
	})
	if err != nil {
		t.Fatal(err)
	}
	at := time.Date(2026, time.January, 7, 17, 0, 0, 0, time.UTC)
	zone := time.FixedZone("America/New_York", -18000)
	matches := []TriggerID{"daily"}
	evaluate := func(step Step) BranchDecision {
		t.Helper()
		roots, rootsErr := branchRoots(step)
		if rootsErr != nil {
			t.Fatal(rootsErr)
		}
		ids, idsErr := requiredPreparedConditionEntityIDs(roots...)
		if idsErr != nil || len(ids) != 0 {
			t.Fatalf("required IDs = %v, %v", ids, idsErr)
		}
		result, evalErr := evaluateBranch(step, roots, ids, matches, devices.EntityStateSnapshot{}, at, zone, nil)
		if evalErr != nil {
			t.Fatal(evalErr)
		}
		envelope, encodeErr := EncodeStepExecutionDetails(BranchExecutionDetails{Decision: result})
		if encodeErr != nil {
			t.Fatal(encodeErr)
		}
		details, decodeErr := DecodeStepExecutionDetails(step.ID, envelope)
		if decodeErr != nil {
			t.Fatal(decodeErr)
		}
		retained := details.(BranchExecutionDetails).Decision
		validationErr := ValidateBranchDecisionWithPreparedSnapshot(retained, definition, matches)
		if validationErr != nil {
			t.Fatal(validationErr)
		}
		return retained
	}
	gate := definition.Steps[0]
	selected := evaluate(gate).Body.(IfDecision).Result.(IfSelected)
	if selected.Arm != IfThen || len(selected.Evaluation.Nodes) != 2 ||
		selected.Evaluation.Nodes[1].Result() != ConditionFalse {
		t.Fatalf("daily at noon: %+v", selected)
	}
	nested := evaluate(gate.Body.(IfStep).Then[0])
	chosen := nested.Body.(ChooseDecision).Result.(ChooseSelected)
	if chosen.BranchID != "other" || len(chosen.Evaluations) != 2 ||
		len(chosen.Evaluations[0].Evaluation.Nodes) != 3 {
		t.Fatalf("seasonal guard: %+v", chosen)
	}
	// The daily alternative keeps the OR true even if the clock leaf is falsified.
	nodes := chosen.Evaluations[0].Evaluation.Nodes
	clock := nodes[2].Evidence.(DateTimeEvidence)
	clock.Matched = true
	nodes[2].Evidence = clock
	err = ValidateBranchDecisionWithPreparedSnapshot(nested, definition, matches)
	if !errors.Is(err, ErrInvalidAutomation) {
		t.Fatalf("corrupt nested evidence: %v", err)
	}
}
