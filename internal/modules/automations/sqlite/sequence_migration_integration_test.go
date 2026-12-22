//go:build integration

package sqlite_test

import (
	"fmt"
	"path/filepath"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestSequenceMigrationDecodesLegacyHeldStateRunAndSkip(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "history.db"), 35)
	provider, err := db.NewMigrationProvider(database)
	if err != nil {
		t.Fatal(err)
	}
	owner := newAutomationIDString(t)
	runID, skipID := newRunIDString(t), newSkipIDString(t)
	// Seed the v35 wire format directly. The retained revision has no current head.
	entity := newEntityID(t)
	legacy := fmt.Sprintf(`{"id":"held","kind":"held_state","entity_id":%q,
		"comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":10}`, entity)
	const definition = `{"name":"Laundry","enabled":%t,"triggers":[%s],
		"steps":[{"id":"wait","kind":"delay","duration_ms":30000}]}`
	insertDefinitionRevision(t, database, owner, 1, fmt.Sprintf(definition, true, legacy))
	active, disabled := newAutomationIDString(t), newAutomationIDString(t)
	triggers := legacy + "," + strings.Replace(legacy, `"held"`, `"pending"`, 1) +
		"," + strings.Replace(legacy, `"held"`, `"idle"`, 1)
	insertDefinitionRevision(t, database, active, 2, fmt.Sprintf(definition, true, triggers))
	insertDefinitionRevision(t, database, disabled, 1, fmt.Sprintf(definition, false, legacy))
	mustExec(t, database, `INSERT INTO automations (id, revision, created_at, updated_at)
		VALUES (?, 2, ?, ?), (?, 1, ?, ?)`, active, migrationTimestamp, migrationTimestamp,
		disabled, migrationTimestamp, migrationTimestamp)
	mustExec(t, database, `INSERT INTO automation_holds
		(automation_id, revision, trigger_id, last_receive_order, phase, started_at, due_at)
		VALUES (?, 2, 'held', 11, 'consumed', NULL, NULL),
		       (?, 2, 'pending', 12, 'pending', ?, '2026-09-01T00:00:10.000000000Z'),
		       (?, 2, 'idle', 13, 'idle', NULL, NULL)`, active, active, migrationTimestamp, active)

	start := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	stage := func(at time.Time) automations.StageEvidence {
		return automations.StageEvidence{
			StartedAt: at, DueAt: at.Add(10 * time.Second), ConfirmedAt: at.Add(11*time.Second + time.Nanosecond),
		}
	}
	first, second := stage(start), stage(start.Add(15*time.Second))
	const decision = `{"mode":"not_configured","bypass_requested":false}`
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_matched_trigger_ids_json,
		hold_trigger_id, hold_started_at, hold_due_at, condition_decision_json, data_evidence
	) VALUES (?, ?, 'Laundry', 'run', 1, ?, 1, 'held_state', 'running', ?, '["held"]', 'held', ?, ?, ?, 'recorded')`,
		runID, owner, encodeStoredTimestamp(first.ConfirmedAt), encodeStoredTimestamp(first.ConfirmedAt),
		encodeStoredTimestamp(first.StartedAt), encodeStoredTimestamp(first.DueAt), decision)
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, skip_source, skip_reason,
		skip_matched_triggers_json, hold_trigger_id, hold_started_at, hold_due_at, condition_decision_json
	) VALUES (?, ?, 'Laundry', 'skip', 1, ?, 'held_state', 'automation_busy', ?, 'held', ?, ?, ?)`,
		skipID, owner, encodeStoredTimestamp(second.ConfirmedAt), "["+legacy+"]",
		encodeStoredTimestamp(second.StartedAt), encodeStoredTimestamp(second.DueAt), decision)

	if _, err = provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	repo := newAutomationRepository(t, database)
	wantTriggers := []automations.Trigger{{ID: "held", Body: singleStageTrigger(entity)}}
	wantCause := func(stage automations.StageEvidence) automations.SequenceCause {
		return automations.SequenceCause{Evidence: automations.SequenceEvidence{
			TriggerID: "held", Stages: []automations.StageEvidence{stage},
		}}
	}
	entry, err := repo.GetHistoryEntry(ctx, automations.AutomationID(owner), runID)
	if err != nil {
		t.Fatal(err)
	}
	run := runEntry(entry)
	if run == nil || !reflect.DeepEqual(run.Cause, wantCause(first)) || !run.StartedAt.Equal(first.ConfirmedAt) ||
		!reflect.DeepEqual(run.Snapshot.Triggers, wantTriggers) ||
		!reflect.DeepEqual(run.MatchedTriggerIDs, []automations.TriggerID{"held"}) {
		t.Fatalf("migrated Run = %#v", entry)
	}
	entry, err = repo.GetHistoryEntry(ctx, automations.AutomationID(owner), skipID)
	if err != nil {
		t.Fatal(err)
	}
	skip := skipEntry(entry)
	if skip == nil || !reflect.DeepEqual(skip.Cause, wantCause(second)) || !skip.SkippedAt.Equal(second.ConfirmedAt) ||
		skip.Reason != automations.SkipBusy || !reflect.DeepEqual(skip.MatchedTriggers, wantTriggers) {
		t.Fatalf("migrated Skip = %#v", entry)
	}
	record, err := repo.GetAutomation(ctx, automations.AutomationID(active))
	wantStatuses := []automations.SequenceStatus{
		{TriggerID: "held", Stage: 1, Rearming: true},
		{TriggerID: "pending", Stage: 1},
		{TriggerID: "idle", Stage: 1},
	}
	if err != nil || record.Revision != 2 || !reflect.DeepEqual(record.SequenceStatuses, wantStatuses) {
		t.Fatalf("migrated active Automation = %#v, %v", record, err)
	}
	record, err = repo.GetAutomation(ctx, automations.AutomationID(disabled))
	if err != nil || record.Definition.Enabled || len(record.SequenceStatuses) != 0 ||
		!reflect.DeepEqual(record.Definition.Triggers, wantTriggers) {
		t.Fatalf("migrated disabled Automation = %#v, %v", record, err)
	}
}
