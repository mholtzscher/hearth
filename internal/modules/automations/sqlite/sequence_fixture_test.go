//go:build integration

package sqlite_test

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

type sequenceFixture struct {
	path    string
	db      *sql.DB
	repo    *sqlite.AutomationRepository
	record  automations.Record
	startup time.Time
	now     time.Time
	order   int64
}

func dryerTrigger(entity devices.EntityID) automations.SequenceTrigger {
	return automations.SequenceTrigger{
		WithinSeconds: new(int64(14400)),
		Stages: []automations.SequenceStage{
			{EntityID: entity, ForSeconds: 15, Comparisons: []automations.ObservationComparison{
				{Operator: automations.ComparisonEqual, Operand: json.RawMessage(`true`)},
			}},
			{EntityID: entity, ForSeconds: 60, Comparisons: []automations.ObservationComparison{
				{Operator: automations.ComparisonEqual, Operand: json.RawMessage(`false`)},
			}},
		},
	}
}

func newSequenceFixture(
	t *testing.T, body automations.SequenceTrigger, condition *automations.Condition,
) *sequenceFixture {
	t.Helper()
	f := &sequenceFixture{path: filepath.Join(t.TempDir(), "sequence.db")}
	f.reopen(t, sequenceTime(-1))
	definition := validDomainDefinition(t)
	definition.Triggers = []automations.Trigger{{ID: "dryer", Body: body}}
	definition.Conditions = condition
	record, err := f.repo.CreateAutomation(t.Context(), definition)
	if err != nil {
		t.Fatal(err)
	}
	f.record = record
	return f
}

// All observations and ticks use elapsed seconds from an arbitrary synthetic UTC origin.
func sequenceTime(seconds int) time.Time {
	return time.Unix(1_700_000_000+int64(seconds), 0).UTC()
}

func (f *sequenceFixture) reopen(t *testing.T, at time.Time) {
	t.Helper()
	if f.db != nil {
		if err := f.db.Close(); err != nil {
			t.Fatal(err)
		}
	}
	f.now, f.startup = at, at
	f.db = dbtest.OpenMigrated(t, f.path)
	f.repo = sqlite.NewAutomationRepository(f.db, automations.Dependencies{
		Now: func() time.Time { return f.now },
	}, automations.DiscardRunCompleted)
	if err := f.repo.ResetPendingHeldStates(t.Context()); err != nil {
		t.Fatal(err)
	}
}

func (f *sequenceFixture) seed(
	t *testing.T, entity devices.EntityID, at time.Time, value string,
) automations.ObservationFact {
	t.Helper()
	f.order++
	fact, order := heldObservationFact(t, entity, at, value, f.order)
	seedHeldStateEntity(t, f.db, entity, fact, order)
	return fact
}

func (f *sequenceFixture) deliver(t *testing.T, fact automations.ObservationFact, at time.Time) {
	t.Helper()
	f.now = at
	result, err := f.repo.AdmitDeviceFact(t.Context(), fact, stateSnapshotWith(), at, f.startup)
	if err != nil || result.Outcome.MatchedAutomations != 0 {
		t.Fatalf("Fact admission at %v: %+v, %v", at, result.Outcome, err)
	}
}

func (f *sequenceFixture) report(t *testing.T, entity devices.EntityID, at time.Time, value string) {
	t.Helper()
	f.deliver(t, f.seed(t, entity, at, value), at)
}

func (f *sequenceFixture) tick(t *testing.T, at time.Time, count int, final bool) automations.AdmissionResult {
	t.Helper()
	f.now = at
	candidates, err := f.repo.ListDueHeldStates(t.Context(), at, 1)
	if err != nil || len(candidates) != count || (count > 0 && candidates[0].FinalStage != final) {
		t.Fatalf("candidates at %v: %+v, %v", at, candidates, err)
	}
	result, processed, err := f.repo.AdmitDueHeldStates(t.Context(), stateSnapshotWith(), at, at, 1)
	if err != nil || processed != count || (!final && result.Outcome.MatchedAutomations != 0) {
		t.Fatalf("tick at %v: %d processed, %+v, %v", at, processed, result.Outcome, err)
	}
	return result
}

func (f *sequenceFixture) status(t *testing.T, stage int, due, deadline *time.Time) {
	t.Helper()
	f.checkStatus(t, stage, due, deadline, false)
}

func (f *sequenceFixture) waitingForRelease(t *testing.T) {
	t.Helper()
	f.checkStatus(t, 1, nil, nil, true)
}

func (f *sequenceFixture) checkStatus(t *testing.T, stage int, due, deadline *time.Time, rearming bool) {
	t.Helper()
	record, err := f.repo.GetAutomation(t.Context(), f.record.ID)
	if err != nil || len(record.SequenceStatuses) != 1 {
		t.Fatalf("detail: %+v, %v", record.SequenceStatuses, err)
	}
	s := record.SequenceStatuses[0]
	if s.Rearming != rearming || s.Stage != stage || s.TriggerID != "dryer" || !sameSequenceTime(s.DueAt, due) ||
		!sameSequenceTime(s.Deadline, deadline) {
		t.Fatalf("status %+v, want stage %d due %v deadline %v rearming %t", s, stage, due, deadline, rearming)
	}
}

func sameSequenceTime(a, b *time.Time) bool {
	return a == b || (a != nil && b != nil && a.Equal(*b))
}
