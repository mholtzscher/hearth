//go:build integration

package sqlite_test

import (
	"path/filepath"
	"reflect"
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
	definition := heldStateDefinition(t, newEntityID(t), nil)
	snapshot, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	matched, err := automations.EncodeMatchedTriggers(definition.Triggers)
	if err != nil {
		t.Fatal(err)
	}
	insertDefinitionRevision(t, database, owner, 1, string(snapshot))

	// A second hold confirms while the first Run is still active. Retain only
	// the revision and history, as after deletion of the Automation.
	start := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	first := automations.HeldStateCause{Evidence: automations.HeldStateEvidence{
		TriggerID: "held", StartedAt: start, DueAt: start.Add(10 * time.Second),
	}}
	second := automations.HeldStateCause{Evidence: automations.HeldStateEvidence{
		TriggerID: "held", StartedAt: start.Add(15 * time.Second), DueAt: start.Add(25 * time.Second),
	}}
	const decision = `{"mode":"not_configured","bypass_requested":false}`
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_matched_trigger_ids_json,
		hold_trigger_id, hold_started_at, hold_due_at, condition_decision_json, data_evidence
	) VALUES (?, ?, ?, 'run', 1, ?, 1, 'held_state', 'running', ?, '["held"]', 'held', ?, ?, ?, 'recorded')`,
		runID, owner, definition.Name, encodeStoredTimestamp(first.Evidence.DueAt),
		encodeStoredTimestamp(first.Evidence.DueAt), encodeStoredTimestamp(first.Evidence.StartedAt),
		encodeStoredTimestamp(first.Evidence.DueAt), decision)
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, skip_source, skip_reason,
		skip_matched_triggers_json, hold_trigger_id, hold_started_at, hold_due_at, condition_decision_json
	) VALUES (?, ?, ?, 'skip', 1, ?, 'held_state', 'automation_busy', ?, 'held', ?, ?, ?)`,
		skipID, owner, definition.Name, encodeStoredTimestamp(second.Evidence.DueAt), string(matched),
		encodeStoredTimestamp(second.Evidence.StartedAt), encodeStoredTimestamp(second.Evidence.DueAt), decision)

	if _, err = provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	repo := newAutomationRepository(t, database)
	entry, err := repo.GetHistoryEntry(ctx, automations.AutomationID(owner), runID)
	if err != nil {
		t.Fatal(err)
	}
	run := runEntry(entry)
	if run == nil || run.Cause != first || !run.StartedAt.Equal(first.Evidence.DueAt) ||
		!reflect.DeepEqual(run.MatchedTriggerIDs, []automations.TriggerID{"held"}) {
		t.Fatalf("migrated held-state Run = %#v", entry)
	}
	retained, err := automations.EncodeDefinition(run.Snapshot)
	if err != nil || string(retained) != string(snapshot) {
		t.Fatalf("migrated Run snapshot = %s, %v; want %s", retained, err, snapshot)
	}
	entry, err = repo.GetHistoryEntry(ctx, automations.AutomationID(owner), skipID)
	if err != nil {
		t.Fatal(err)
	}
	skip := skipEntry(entry)
	if skip == nil || skip.Cause != second || !skip.SkippedAt.Equal(second.Evidence.DueAt) ||
		skip.Reason != automations.SkipBusy || !reflect.DeepEqual(skip.MatchedTriggers, definition.Triggers) {
		t.Fatalf("migrated held-state Skip = %#v", entry)
	}
}
