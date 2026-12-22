//go:build integration

package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestSequenceDryerTrace(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.status(t, 2, nil, new(sequenceTime(14415)))
	f.report(t, entity, sequenceTime(5473), "false")
	first := f.tick(t, sequenceTime(5533), 1, true)
	if len(first.StartedRuns) != 1 || !first.StartedRuns[0].StartedAt.Equal(sequenceTime(5533)) {
		t.Fatalf("first decision: %+v", first.Outcome)
	}
	if err := f.repo.InterruptActiveRuns(t.Context(), sequenceTime(5572), automations.FailureCoreStopping); err != nil {
		t.Fatal(err)
	}
	f.waitingForRelease(t)
	f.report(t, entity, sequenceTime(6994), "true")
	f.status(t, 1, new(sequenceTime(7009)), nil)
	f.report(t, entity, sequenceTime(6997), "false")
	f.tick(t, sequenceTime(7009), 0, false)
	f.report(t, entity, sequenceTime(10368), "true")
	f.tick(t, sequenceTime(10383), 1, false)
	f.status(t, 2, nil, new(sequenceTime(24783)))
	f.report(t, entity, sequenceTime(12424), "false")
	second := f.tick(t, sequenceTime(12484), 1, true)
	if len(second.StartedRuns) != 1 || !second.StartedRuns[0].StartedAt.Equal(sequenceTime(12484)) {
		t.Fatalf("second decision: %+v", second.Outcome)
	}
	f.tick(t, sequenceTime(12485), 0, false)
	f.waitingForRelease(t)
	if _, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, validDomainDefinition(t)); err != nil {
		t.Fatal(err)
	}
	entry, err := f.repo.GetHistoryEntry(t.Context(), f.record.ID, string(first.StartedRuns[0].ID))
	if err != nil {
		t.Fatal(err)
	}
	cause, ok := runEntry(entry).Cause.(automations.SequenceCause)
	if !ok || cause.Evidence.TriggerID != "dryer" || len(cause.Evidence.Stages) != 2 ||
		!cause.Evidence.Stages[0].ConfirmedAt.Equal(sequenceTime(15)) ||
		!cause.Evidence.Stages[1].ConfirmedAt.Equal(sequenceTime(5533)) ||
		!sameSequenceTime(cause.Evidence.Deadline, new(sequenceTime(14415))) {
		t.Fatalf("retained evidence: %+v", cause)
	}
}

func TestSequenceRestartDiscardsTimersAndPreservesDeadline(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.reopen(t, sequenceTime(20))
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(20), "true")
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(21), "true")
	f.tick(t, sequenceTime(36), 1, false)
	deadline := sequenceTime(14436)
	f.report(t, entity, sequenceTime(60), "false")
	f.reopen(t, sequenceTime(90))
	f.status(t, 2, nil, &deadline)
	f.tick(t, sequenceTime(120), 0, false)
	f.report(t, entity, sequenceTime(121), "false")
	f.status(t, 2, new(sequenceTime(181)), &deadline)
	f.reopen(t, deadline.Add(time.Second))
	f.status(t, 1, nil, nil)
	f.tick(t, f.now, 0, false)
}

func TestSequenceOnlyFreshActiveReportsStartTimers(t *testing.T) {
	t.Parallel()
	a, b := newEntityID(t), newEntityID(t)
	body := dryerTrigger(a)
	body.Stages[1].EntityID = b
	body.WithinSeconds = nil
	f := newSequenceFixture(t, body, nil)
	f.report(t, b, sequenceTime(0), "false")
	f.report(t, a, sequenceTime(1), "true")
	f.tick(t, sequenceTime(16), 1, false)
	f.report(t, b, sequenceTime(16), "false")
	f.status(t, 2, nil, nil)
	old := f.seed(t, b, sequenceTime(25), "false")
	stale := f.seed(t, b, sequenceTime(17), "false")
	f.deliver(t, stale, sequenceTime(48))
	f.deliver(t, old, sequenceTime(49))
	pruned, _ := heldObservationFact(t, b, sequenceTime(50), "false", 99)
	f.deliver(t, pruned, pruned.EmittedAt)
	f.status(t, 2, nil, nil)
	fact := f.seed(t, b, sequenceTime(60), "false")
	fact.Disposition = devices.DispositionUnchanged
	f.deliver(t, fact, fact.EmittedAt)
	f.report(t, b, sequenceTime(61), "false")
	f.status(t, 2, new(sequenceTime(120)), nil)
	f.report(t, b, sequenceTime(62), "true")
	f.deliver(t, fact, sequenceTime(63))
	f.status(t, 2, nil, nil)
	f.report(t, b, sequenceTime(64), "false")
	f.status(t, 2, new(sequenceTime(124)), nil)
}

func TestSequenceDefinitionChangesClearProgressOnlyOnCommit(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	def := f.record.Definition
	def.Enabled = false
	ctx := t.Context()
	if _, err := f.repo.ReplaceAutomation(ctx, f.record.ID, 2, def); !errors.Is(err, automations.ErrRevisionConflict) {
		t.Fatalf("stale edit: %v", err)
	}
	f.status(t, 2, nil, new(sequenceTime(14415)))
	if _, err := f.repo.ReplaceAutomation(ctx, f.record.ID, 1, def); err != nil {
		t.Fatal(err)
	}
	record, err := f.repo.GetAutomation(ctx, f.record.ID)
	if err != nil || len(record.SequenceStatuses) != 0 {
		t.Fatalf("disabled status: %+v, %v", record.SequenceStatuses, err)
	}
	def.Enabled = true
	if _, err = f.repo.ReplaceAutomation(ctx, f.record.ID, 2, def); err != nil {
		t.Fatal(err)
	}
	f.status(t, 1, nil, nil)
	f.report(t, entity, sequenceTime(3600), "true")
	if err = f.repo.DeleteAutomation(ctx, f.record.ID, 3); err != nil {
		t.Fatal(err)
	}
	f.tick(t, sequenceTime(3615), 0, false)
}

func TestSequenceStartupRejectsCorruptionBeforeCleanup(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		corrupt string
	}{
		{"pending timer", `UPDATE automation_sequences SET due_at = ? WHERE trigger_id = 'dryer'`},
		{"expired prefix", `UPDATE automation_sequences SET completed_json = '[{}]' WHERE trigger_id = 'dryer'`},
		{"stale revision", `UPDATE automation_sequences SET revision = revision + 1 WHERE trigger_id = 'dryer'`},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			entity := newEntityID(t)
			body := dryerTrigger(entity)
			f := newSequenceFixture(t, body, nil)
			def := f.record.Definition
			def.Triggers = append(def.Triggers, automations.Trigger{ID: "another", Body: body})
			ctx := t.Context()
			if _, err := f.repo.ReplaceAutomation(ctx, f.record.ID, 1, def); err != nil {
				t.Fatal(err)
			}
			f.report(t, entity, sequenceTime(0), "true")
			f.tick(t, sequenceTime(15), 1, false)
			f.tick(t, sequenceTime(15), 1, false)
			f.report(t, entity, sequenceTime(16), "false")
			if test.name == "pending timer" {
				mustExec(t, f.db, test.corrupt, encodeStoredTimestamp(sequenceTime(77)))
			} else {
				mustExec(t, f.db, test.corrupt)
			}
			err := f.repo.ResetPendingHeldStatesAt(ctx, sequenceTime(14416))
			if err == nil || errors.Is(err, automations.ErrInvalidAutomation) {
				t.Fatalf("startup must report internal corruption: %v", err)
			}
			var retained int
			err = f.db.QueryRowContext(ctx, `SELECT count(*) FROM automation_sequences
				WHERE started_at IS NOT NULL AND due_at IS NOT NULL AND deadline IS NOT NULL
				AND completed_json <> '[]'`).Scan(&retained)
			if err != nil || retained != 2 {
				t.Fatalf("retained after failed cleanup: %d, %v", retained, err)
			}
		})
	}
}

func TestSequenceDuplicateCannotStartIdenticalNextStageOrNewAttempt(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	body := dryerTrigger(entity)
	body.Stages[1] = body.Stages[0]
	f := newSequenceFixture(t, body, nil)
	first := f.seed(t, entity, sequenceTime(0), "true")
	f.deliver(t, first, sequenceTime(0))
	f.tick(t, sequenceTime(15), 1, false)
	f.deliver(t, first, sequenceTime(16))
	f.status(t, 2, nil, new(sequenceTime(14415)))
	second := f.seed(t, entity, sequenceTime(17), "true")
	f.deliver(t, second, sequenceTime(17))
	result := f.tick(t, sequenceTime(32), 1, true)
	if len(result.StartedRuns) != 1 {
		t.Fatalf("completion: %+v", result.Outcome)
	}
	f.deliver(t, second, sequenceTime(33))
	f.waitingForRelease(t)
	f.tick(t, sequenceTime(48), 0, false)
}

func TestSequenceStepOnlyEditDiscardsEnabledProgress(t *testing.T) {
	t.Parallel()
	entity := newEntityID(t)
	f := newSequenceFixture(t, dryerTrigger(entity), nil)
	f.report(t, entity, sequenceTime(0), "true")
	f.tick(t, sequenceTime(15), 1, false)
	f.report(t, entity, sequenceTime(16), "false")
	f.status(t, 2, new(sequenceTime(76)), new(sequenceTime(14415)))
	def := f.record.Definition
	def.Steps[0].ID = "renamed_step"
	updated, err := f.repo.ReplaceAutomation(t.Context(), f.record.ID, 1, def)
	if err != nil || !updated.Definition.Enabled || updated.Revision != 2 {
		t.Fatalf("step edit: %+v, %v", updated, err)
	}
	f.status(t, 1, nil, nil)
	f.tick(t, sequenceTime(76), 0, false)
}
