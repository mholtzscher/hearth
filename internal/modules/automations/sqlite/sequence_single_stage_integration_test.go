//go:build integration

package sqlite_test

import (
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestSingleStageRestartAndRearmingRespectReceiveOrder(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, singleStageTrigger(entity), nil)
	older := f.seed(t, entity, sequenceTime(0), "false")
	first := f.seed(t, entity, sequenceTime(1), "true")
	f.deliver(t, first, sequenceTime(1))
	f.deliver(t, older, sequenceTime(2))
	f.deliver(t, first, sequenceTime(3))
	f.status(t, 1, new(sequenceTime(11)), nil)

	f.reopen(t, sequenceTime(12))
	f.tick(t, sequenceTime(12), 0, 0)
	unchanged := f.seed(t, entity, sequenceTime(13), "true")
	unchanged.Disposition = devices.DispositionUnchanged
	f.deliver(t, unchanged, sequenceTime(13))
	f.status(t, 1, new(sequenceTime(23)), nil)

	// State already reflects both reports when the decision commits.
	off := f.seed(t, entity, sequenceTime(14), "false")
	on := f.seed(t, entity, sequenceTime(15), "true")
	result := f.tick(t, sequenceTime(23), 1, 1)
	if len(result.StartedRuns) != 1 {
		t.Fatalf("single-stage admission: %+v", result.Outcome)
	}
	assertSingleStageCursor(t, f, 5, true)
	f.reopen(t, sequenceTime(24))
	f.deliver(t, off, sequenceTime(25))
	f.deliver(t, on, sequenceTime(26))
	assertSingleStageCursor(t, f, 5, true)
	f.report(t, entity, sequenceTime(27), "true")
	f.tick(t, sequenceTime(37), 0, 0)
	f.report(t, entity, sequenceTime(38), "false")
	assertSingleStageCursor(t, f, 7, false)
	f.report(t, entity, sequenceTime(39), "true")
	f.status(t, 1, new(sequenceTime(49)), nil)
}

func TestSingleStageCurrentNonmatchAdvancesCursorWithoutDecision(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, singleStageTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.seed(t, entity, sequenceTime(1), "false")
	result := f.tick(t, sequenceTime(10), 1, 0)
	if len(result.StartedRuns) != 0 || len(result.Skips) != 0 {
		t.Fatalf("nonmatching State: %+v", result)
	}
	assertSingleStageCursor(t, f, 2, false)
}

func assertSingleStageCursor(t *testing.T, f *sequenceFixture, order int64, rearming bool) {
	t.Helper()
	var cursor int64
	var waiting bool
	err := f.db.QueryRowContext(t.Context(), `SELECT last_receive_order, rearming FROM automation_sequences
		WHERE started_at IS NULL AND due_at IS NULL AND deadline IS NULL AND json_array_length(completed_json) = 0`).
		Scan(&cursor, &waiting)
	if err != nil || cursor != order || waiting != rearming {
		t.Fatalf("cursor=%d rearming=%t, want %d and %t: %v", cursor, waiting, order, rearming, err)
	}
}

func TestSingleStageEvaluatesFreshSnapshotWithoutMovingDueCutoff(t *testing.T) {
	t.Parallel()
	entity, guard := newEntityID(t), newEntityID(t)
	f := newSequenceFixture(t, singleStageTrigger(entity), &automations.Condition{
		ID: "guard", Body: automations.EntityStateCondition{
			EntityID: guard, Operator: automations.ComparisonEqual, Operand: []byte("true"),
			MaxAgeSeconds: new(int64(1)),
		},
	})
	f.report(t, entity, sequenceTime(0), "true")
	due, evaluated := sequenceTime(10), sequenceTime(12)
	f.now = evaluated
	snapshot := stateSnapshotWith(presentStateEntry(t, guard, "true", evaluated))
	ctx := t.Context()
	result, count, err := f.repo.AdmitDueSequences(ctx, snapshot, sequenceTime(9), evaluated, time.UTC, 1)
	if err != nil || count != 0 || result.Outcome.MatchedAutomations != 0 ||
		len(result.StartedRuns) != 0 || len(result.Skips) != 0 {
		t.Fatalf("early cutoff: %d, %+v, %v", count, result.Outcome, err)
	}
	f.status(t, 1, &due, nil)
	result, count, err = f.repo.AdmitDueSequences(ctx, snapshot, due, evaluated, time.UTC, 1)
	if err != nil || count != 1 || result.Outcome.MatchedAutomations != 1 ||
		len(result.StartedRuns) != 1 || len(result.Skips) != 0 {
		t.Fatalf("fresh snapshot: %d, %+v, %v", count, result.Outcome, err)
	}
	run := result.StartedRuns[0]
	detail := runEntry(historyEntry(t, f.repo, f.record.ID, string(run.ID)))
	if detail == nil || !detail.StartedAt.Equal(evaluated) {
		t.Fatalf("persisted Run: %+v", detail)
	}
	evaluation := detail.ConditionDecision.DecisionEvaluation()
	if evaluation == nil || evaluation.Result != automations.ConditionTrue || !evaluation.EvaluatedAt.Equal(evaluated) {
		t.Fatalf("persisted evaluation: %+v", evaluation)
	}
	want := automations.SequenceCause{Evidence: automations.SequenceEvidence{
		TriggerID: "dryer",
		Stages: []automations.StageEvidence{{
			StartedAt: sequenceTime(0), DueAt: due, ConfirmedAt: evaluated,
		}},
	}}
	summary := firstHistorySummary(t, f.repo, f.record.ID)
	if !reflect.DeepEqual(run.Cause, want) || !reflect.DeepEqual(detail.Cause, want) ||
		!reflect.DeepEqual(summary.Cause, want) {
		t.Fatalf("causes: admitted=%+v detail=%+v summary=%+v", run.Cause, detail.Cause, summary.Cause)
	}
}
