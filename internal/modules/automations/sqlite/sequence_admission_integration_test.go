//go:build integration

package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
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
			f.tick(t, sequenceTime(15), 1, 0)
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
				f.tick(t, expiry, 0, 0)
			case "late evaluation":
				result, processed, err := f.repo.AdmitDueSequences(t.Context(), stateSnapshotWith(),
					sequenceTime(120), expiry.Add(time.Second), time.UTC, 1)
				if err != nil || processed != 1 || result.Outcome.MatchedAutomations != 0 {
					t.Fatalf("late evaluation: %+v, %d, %v", result.Outcome, processed, err)
				}
			default:
				f.tick(t, expiry, 1, 0)
			}
			f.deliver(t, f.seed(t, entity, expiry.Add(-time.Second), "true"), expiry.Add(2*time.Second))
			f.status(t, 1, nil, nil)
		})
	}
}

func TestSequenceExpiryActivatesAtDeadline(t *testing.T) {
	t.Parallel()
	for _, mode := range []string{"intake", "delayed tick", "startup"} {
		t.Run(mode, func(t *testing.T) {
			t.Parallel()
			entity := newEntityID(t)
			f := newSequenceFixture(t, dryerTrigger(entity), nil)
			f.report(t, entity, sequenceTime(0), "true")
			f.tick(t, sequenceTime(15), 1, 0)
			expiry := sequenceTime(14415)
			cleanup := expiry.Add(2 * time.Second)
			switch mode {
			case "delayed tick":
				f.tick(t, cleanup, 1, 0)
			case "startup":
				var deadline string
				if err := f.db.QueryRowContext(t.Context(), "SELECT deadline FROM automation_sequences").
					Scan(&deadline); err != nil {
					t.Fatal(err)
				}
				f.reopen(t, cleanup)
				var activated string
				err := f.db.QueryRowContext(t.Context(), "SELECT activated_at FROM automation_sequences").
					Scan(&activated)
				if err != nil || activated != deadline {
					t.Fatalf("activation %q, want expired deadline %q: %v", activated, deadline, err)
				}
				// Startup still requires a report strictly after restart.
				expiry = cleanup
			}
			if mode != "intake" {
				f.deliver(t, f.seed(t, entity, expiry, "true"), cleanup)
				f.status(t, 1, nil, nil)
			}
			start := expiry.Add(time.Second)
			f.deliver(t, f.seed(t, entity, start, "true"), cleanup.Add(time.Second))
			f.status(t, 1, new(start.Add(15*time.Second)), nil)
		})
	}
}

func TestSequenceFinalDecisionRollsBackWithRearming(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, 0)
	f.report(t, entity, sequenceTime(16), "false")
	due := sequenceTime(76)
	mustExec(t, f.db, `CREATE TRIGGER abort_reset BEFORE UPDATE ON automation_sequences
		WHEN NEW.rearming = 1 BEGIN SELECT RAISE(ABORT, 'reset fault'); END`)
	result, processed, err := f.repo.AdmitDueSequences(t.Context(), stateSnapshotWith(), due, due, time.UTC, 10)
	if err == nil || processed != 0 || result.Outcome.MatchedAutomations != 0 || len(result.StartedRuns) != 0 {
		t.Fatalf("failed reset: %+v, %d, %v", result.Outcome, processed, err)
	}
	var count int
	err = f.db.QueryRowContext(t.Context(), `SELECT count(*) FROM automation_history`).Scan(&count)
	if err != nil || count != 0 {
		t.Fatalf("history count after rollback: %d, %v", count, err)
	}
	f.status(t, 2, &due, new(sequenceTime(14415)))
	mustExec(t, f.db, `DROP TRIGGER abort_reset`)
	retry := f.tick(t, due, 1, 1)
	if len(retry.StartedRuns) != 1 {
		t.Fatalf("retry: %+v", retry.Outcome)
	}
	f.tick(t, due, 0, 0)
}

func requireFinalStageSnapshot(t *testing.T, f *sequenceFixture, entity devices.EntityID) time.Time {
	t.Helper()
	f.report(t, entity, sequenceTime(0), "true")
	roots, err := f.repo.ListDueSequenceConditions(t.Context(), sequenceTime(15), 1)
	if err != nil || len(roots) != 0 {
		t.Fatalf("intermediate stage Conditions: %+v, %v", roots, err)
	}
	f.tick(t, sequenceTime(15), 1, 0)
	f.report(t, entity, sequenceTime(16), "false")
	due := sequenceTime(76)
	roots, err = f.repo.ListDueSequenceConditions(t.Context(), due, 1)
	if err != nil || len(roots) != 1 || roots[0].ID != "guard" {
		t.Fatalf("final stage Conditions: %+v, %v", roots, err)
	}
	result, _, err := f.repo.AdmitDueSequences(t.Context(), stateSnapshotWith(), due, due, time.UTC, 1)
	if !errors.Is(err, automations.ErrConditionSnapshotRequired) || result.Outcome.MatchedAutomations != 0 {
		t.Fatalf("missing coverage: %+v, %v", result.Outcome, err)
	}
	return due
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
			due := requireFinalStageSnapshot(t, f, entity)
			snapshot := stateSnapshotWith(devices.EntityStateSnapshotEntry{EntityID: guard})
			if reason == automations.SkipConditionsFalse {
				snapshot = stateSnapshotWith(presentStateEntry(t, guard, "false", due))
			}
			result, count, err := f.repo.AdmitDueSequences(t.Context(), snapshot, due, due, time.UTC, 1)
			if err != nil || count != 1 || result.Outcome.MatchedAutomations != 1 ||
				len(result.Skips) != 1 || result.Skips[0].Reason != reason {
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
			f.waitingForRelease(t)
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
	f.tick(t, sequenceTime(15), 1, 0)
	f.tick(t, sequenceTime(15), 1, 0)
	f.tick(t, sequenceTime(30), 0, 0)
	record, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err != nil || len(record.SequenceStatuses) != 2 || record.SequenceStatuses[0].TriggerID != "dryer" ||
		record.SequenceStatuses[1].TriggerID != "another" {
		t.Fatalf("definition order: %+v, %v", record.SequenceStatuses, err)
	}
	f.report(t, entity, sequenceTime(60), "true")
	first := f.tick(t, sequenceTime(75), 1, 1)
	second := f.tick(t, sequenceTime(75), 1, 1)
	if len(first.StartedRuns) != 1 || first.StartedRuns[0].MatchedTriggerIDs[0] != "another" ||
		len(second.Skips) != 1 || second.Skips[0].Reason != automations.SkipBusy {
		t.Fatalf("ordered decisions: %+v, %+v", first.Outcome, second.Skips)
	}
	f.report(t, entity, sequenceTime(76), "true")
	f.tick(t, sequenceTime(91), 0, 0)
	f.report(t, entity, sequenceTime(92), "false")
	f.report(t, entity, sequenceTime(93), "true")
	f.tick(t, sequenceTime(108), 1, 0)
	f.tick(t, sequenceTime(108), 1, 0)
}

func TestSequenceStateRecheckCancelsOnlyCurrentTimer(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, 0)
	deadline := sequenceTime(14415)
	f.report(t, entity, sequenceTime(16), "false")
	mustExec(t, f.db, `DELETE FROM entity_states`)
	f.tick(t, sequenceTime(76), 1, 0)
	f.status(t, 2, nil, &deadline)
	f.report(t, entity, sequenceTime(120), "false")
	delayed := f.seed(t, entity, sequenceTime(179), "false")
	f.seed(t, entity, sequenceTime(180), "true")
	f.tick(t, sequenceTime(180), 1, 0)
	f.deliver(t, delayed, sequenceTime(181))
	f.status(t, 2, nil, &deadline)
	mustExec(t, f.db, `UPDATE automation_sequences SET completed_json = '[{}]'`)
	_, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err == nil || errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("corrupt stage should cause internal error: %v", err)
	}
}

func TestSequenceLengthsShareOrderedBatchLimit(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	def := f.record.Definition
	def.Triggers = append(def.Triggers, automations.Trigger{ID: "short", Body: singleStageTrigger(entity)})
	if _, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	f.report(t, entity, sequenceTime(0), "true")
	at := sequenceTime(15)
	result, count, err := f.repo.AdmitDueSequences(t.Context(), stateSnapshotWith(), at, at, time.UTC, 1)
	if err != nil || count != 1 || result.Outcome.MatchedAutomations != 1 || len(result.StartedRuns) != 1 ||
		result.StartedRuns[0].MatchedTriggerIDs[0] != "short" {
		t.Fatalf("first batch: %+v, %d, %v", result.Outcome, count, err)
	}
	f.tick(t, at, 1, 0)
	record, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err != nil || len(record.SequenceStatuses) != 2 || record.SequenceStatuses[0].Stage != 2 ||
		!record.SequenceStatuses[1].Rearming {
		t.Fatalf("independent positions: %+v, %v", record.SequenceStatuses, err)
	}
}

func TestSequenceConditionLookupLimitsDueStagesBeforeSelectingRoots(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), &automations.Condition{
		ID: "guard", Body: automations.EntityStateCondition{
			EntityID: newEntityID(t), Operator: automations.ComparisonEqual, Operand: []byte("true"),
		},
	})
	def := f.record.Definition
	final := singleStageTrigger(entity)
	final.Stages[0].ForSeconds = 20 // The dryer's intermediate stage is due at 15 seconds.
	def.Triggers = append(def.Triggers, automations.Trigger{ID: "final", Body: final})
	if _, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	f.report(t, entity, sequenceTime(0), "true")
	at := sequenceTime(20)
	roots, err := f.repo.ListDueSequenceConditions(t.Context(), at, 1)
	if err != nil || len(roots) != 0 {
		t.Fatalf("limit 1: want no Conditions, got %+v, %v", roots, err)
	}
	roots, err = f.repo.ListDueSequenceConditions(t.Context(), at, 2)
	if err != nil || len(roots) != 1 || roots[0].ID != "guard" {
		t.Fatalf("limit 2: want only guard, got %+v, %v", roots, err)
	}
}
