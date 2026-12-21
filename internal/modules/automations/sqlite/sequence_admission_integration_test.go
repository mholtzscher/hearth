//go:build integration

package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestSequenceExpiryWinsAndReadOnlyStatusProjectsReset(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"no timer", "tie", "late evaluation", "fact"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			entity := newEntityID(t)
			body := dryerTrigger(entity)
			body.WithinSeconds = new(int64(120))
			f := newSequenceFixture(t, body, nil)
			f.report(t, entity, sequenceTime(0), "true")
			f.tick(t, sequenceTime(15), 1, false)
			expiry := sequenceTime(135)
			switch mode {
			case "tie":
				f.report(t, entity, sequenceTime(75), "false")
			case "late evaluation":
				f.report(t, entity, sequenceTime(60), "false")
			}
			f.now = expiry
			f.status(t, 1, nil, nil)
			switch mode {
			case "fact":
				f.report(t, entity, expiry, "true")
				f.tick(t, expiry, 0, false)
			case "late evaluation":
				result, processed, err := f.repo.AdmitDueHeldStates(t.Context(), stateSnapshotWith(),
					sequenceTime(120), expiry.Add(time.Second), 1)
				if err != nil || processed != 1 || result.Outcome.MatchedAutomations != 0 {
					t.Fatalf("late evaluation: %+v, %d, %v", result.Outcome, processed, err)
				}
			default:
				f.tick(t, expiry, 1, false)
			}
			f.deliver(t, f.seed(t, entity, expiry.Add(-time.Second), "true"), expiry.Add(2*time.Second))
			f.status(t, 1, nil, nil)
		})
	}
}

func TestSequenceFinalDecisionRollsBackWithReset(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.report(t, entity, sequenceTime(16), "false")
	due := sequenceTime(76)
	mustExec(t, f.db, `CREATE TRIGGER abort_reset BEFORE UPDATE ON automation_sequences
		WHEN NEW.completed_json = '[]' BEGIN SELECT RAISE(ABORT, 'reset fault'); END`)
	result, processed, err := f.repo.AdmitDueHeldStates(t.Context(), stateSnapshotWith(), due, due, 10)
	if err == nil || processed != 0 || len(result.StartedRuns) != 0 {
		t.Fatalf("failed reset: %+v, %d, %v", result.Outcome, processed, err)
	}
	var count int
	err = f.db.QueryRowContext(t.Context(), `SELECT count(*) FROM automation_history`).Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("history count after rollback: %d, %v", count, err)
	}
	f.status(t, 2, &due, new(sequenceTime(14415)))
	mustExec(t, f.db, `DROP TRIGGER abort_reset`)
	retry := f.tick(t, due, 1, true)
	if len(retry.StartedRuns) != 1 {
		t.Fatalf("retry: %+v", retry.Outcome)
	}
	f.tick(t, due, 0, false)
}

func TestSequenceFinalStageRequiresConditionCoverageAndRetainsSkip(t *testing.T) {
	t.Parallel()
	for _, reason := range []automations.SkipReason{automations.SkipConditionsFalse, automations.SkipConditionsUnknown} {
		t.Run(string(reason), func(t *testing.T) {
			t.Parallel()
			entity, guard := newEntityID(t), newEntityID(t)
			f := newSequenceFixture(t, dryerTrigger(entity), &automations.Condition{
				ID: "guard", Body: automations.EntityStateCondition{
					EntityID: guard, Operator: automations.ComparisonEqual, Operand: []byte("true"),
				},
			})
			f.report(t, entity, sequenceTime(0), "true")
			f.tick(t, sequenceTime(15), 1, false)
			f.report(t, entity, sequenceTime(16), "false")
			due := sequenceTime(76)
			_, _, err := f.repo.AdmitDueHeldStates(t.Context(), stateSnapshotWith(), due, due, 1)
			if !errors.Is(err, automations.ErrConditionSnapshotRequired) {
				t.Fatalf("missing coverage: %v", err)
			}
			snapshot := stateSnapshotWith(absentEntityEntry(guard))
			if reason == automations.SkipConditionsFalse {
				snapshot = stateSnapshotWith(presentStateEntry(t, guard, "false", due))
			}
			result, count, err := f.repo.AdmitDueHeldStates(t.Context(), snapshot, due, due, 1)
			if err != nil || count != 1 || len(result.Skips) != 1 || result.Skips[0].Reason != reason {
				t.Fatalf("final decision: %+v, %d, %v", result.Skips, count, err)
			}
			entry, err := f.repo.GetHistoryEntry(t.Context(), f.record.ID, string(result.Skips[0].SkipID))
			if err != nil {
				t.Fatal(err)
			}
			cause, ok := skipEntry(entry).Cause.(automations.SequenceCause)
			if !ok || len(cause.Evidence.Stages) != 2 || !cause.Evidence.Stages[1].ConfirmedAt.Equal(due) {
				t.Fatalf("retained Skip: %+v", cause)
			}
			f.status(t, 1, nil, nil)
		})
	}
}

func TestSequenceIndependentIdenticalStagesAndBusyDecision(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	body := dryerTrigger(entity)
	body.Stages[1] = body.Stages[0]
	f := newSequenceFixture(t, body, nil)
	def := f.record.Definition
	def.Triggers = append(def.Triggers, automations.Trigger{ID: "another", Body: body})
	if _, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.tick(t, sequenceTime(15), 1, false)
	f.tick(t, sequenceTime(30), 0, false)
	record, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err != nil || len(record.SequenceStatuses) != 2 || record.SequenceStatuses[0].TriggerID != "dryer" ||
		record.SequenceStatuses[1].TriggerID != "another" {
		t.Fatalf("definition order: %+v, %v", record.SequenceStatuses, err)
	}
	f.report(t, entity, sequenceTime(60), "true")
	first := f.tick(t, sequenceTime(75), 1, true)
	second := f.tick(t, sequenceTime(75), 1, true)
	if len(first.StartedRuns) != 1 || first.StartedRuns[0].MatchedTriggerIDs[0] != "another" ||
		len(second.Skips) != 1 || second.Skips[0].Reason != automations.SkipBusy {
		t.Fatalf("ordered decisions: %+v, %+v", first.Outcome, second.Skips)
	}
	f.report(t, entity, sequenceTime(76), "true")
	f.tick(t, sequenceTime(91), 1, false)
}

func TestSequenceStateRecheckCancelsOnlyCurrentTimer(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	deadline := sequenceTime(14415)
	f.report(t, entity, sequenceTime(16), "false")
	mustExec(t, f.db, `DELETE FROM entity_states`)
	f.tick(t, sequenceTime(76), 1, true)
	f.status(t, 2, nil, &deadline)
	f.report(t, entity, sequenceTime(120), "false")
	delayed := f.seed(t, entity, sequenceTime(179), "false")
	f.seed(t, entity, sequenceTime(180), "true")
	f.tick(t, sequenceTime(180), 1, true)
	f.deliver(t, delayed, sequenceTime(181))
	f.status(t, 2, nil, &deadline)
	mustExec(t, f.db, `UPDATE automation_sequences SET completed_json = '[{}]'`)
	_, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err == nil || errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("corrupt stage should cause internal error: %v", err)
	}
}

func TestSequenceSharesOrderedBatchLimitWithStandaloneHolds(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	def := f.record.Definition
	def.Triggers = append(def.Triggers, heldStateDefinition(t, entity, nil).Triggers...)
	if _, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	f.report(t, entity, sequenceTime(0), "true")
	at := sequenceTime(15)
	candidates, err := f.repo.ListDueHeldStates(t.Context(), at, 2)
	if err != nil || len(candidates) != 2 || candidates[0].Kind != automations.TriggerKindHeldState ||
		!candidates[0].FinalStage || candidates[1].Kind != automations.TriggerKindSequence || candidates[1].FinalStage {
		t.Fatalf("merged candidates: %+v, %v", candidates, err)
	}
	result, count, err := f.repo.AdmitDueHeldStates(t.Context(), stateSnapshotWith(), at, at, 1)
	if err != nil || count != 1 || len(result.StartedRuns) != 1 ||
		automations.CauseSource(result.StartedRuns[0].Cause) != automations.RunSourceHeldState {
		t.Fatalf("first batch: %+v, %d, %v", result.Outcome, count, err)
	}
	f.tick(t, at, 1, false)
	f.status(t, 2, nil, new(sequenceTime(14415)))
}
