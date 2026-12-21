//go:build integration

package db_test

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestAutomationSequenceMigrationPreservesHistoryAndGuardsDowngrade(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "sequences.db"), 35)
	provider, err := db.NewMigrationProvider(database)
	if err != nil {
		t.Fatal(err)
	}
	exec := func(query string, args ...any) {
		t.Helper()
		if _, execErr := database.ExecContext(ctx, query, args...); execErr != nil {
			t.Fatalf("%s: %v", query, execErr)
		}
	}
	scalar := func(query string) string {
		t.Helper()
		var value string
		if scanErr := database.QueryRowContext(ctx, query).Scan(&value); scanErr != nil {
			t.Fatal(scanErr)
		}
		return value
	}
	guarded := func() {
		t.Helper()
		if _, downErr := provider.DownTo(ctx, 35); downErr == nil ||
			!strings.Contains(downErr.Error(), "Cannot downgrade while sequence") {
			t.Fatalf("expected sequence downgrade guard, got %v", downErr)
		}
	}
	const owner = "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const run = "arn_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const skip = "ask_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const stamp = "2026-12-21T00:00:00.000000000Z"
	exec(`INSERT INTO automation_definition_revisions VALUES (?, 1, '{}')`, owner)
	exec(`INSERT INTO automations (id, revision, created_at, updated_at) VALUES (?, 1, ?, ?)`, owner, stamp, stamp)
	exec(`INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_matched_trigger_ids_json, condition_decision_json
	) VALUES (?, ?, 'Legacy', 'run', 1, ?, 1, 'manual', 'running', ?, '[]', '{}')`, run, owner, stamp, stamp)
	exec(`INSERT INTO automation_step_executions (run_id, step_id, sequence, kind, phase, started_at, evidence_json)
		VALUES (?, 'wait', 0, 'delay', 'running', ?, '{"seconds": 30}')`, run, stamp)
	exec(`INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, skip_source, skip_reason,
		skip_matched_triggers_json, condition_decision_json
	) VALUES (?, ?, 'Legacy', 'skip', 1, ?, 'manual', 'conditions_false', '[]', '{}')`, skip, owner, stamp)
	const objects = `SELECT group_concat(sql, ';' ORDER BY name) FROM sqlite_schema
		WHERE tbl_name IN ('automation_history','automation_step_executions') AND type IN ('index','trigger')`
	before := scalar(objects)
	checkLegacy := func() {
		t.Helper()
		if scalar(objects) != before || scalar(`SELECT count(*) FROM pragma_foreign_key_check`) != "0" {
			t.Fatal("history indexes, triggers or foreign key integrity changed")
		}
		if scalar(`SELECT evidence_json FROM automation_step_executions JOIN automation_history ON run_id = id
			WHERE run_source = 'manual' AND step_id = 'wait'`) != `{"seconds": 30}` ||
			scalar(`SELECT skip_reason FROM automation_history WHERE skip_source = 'manual'`) != "conditions_false" {
			t.Fatal("legacy history or Step lost")
		}
	}
	if _, err = provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	checkLegacy()
	if scalar(`SELECT count(*) FROM automation_history WHERE sequence_evidence_json IS NULL`) != "2" {
		t.Fatal("legacy outcomes acquired sequence evidence")
	}
	exec(`INSERT INTO automation_sequences (automation_id, revision, trigger_id, activated_at, completed_json)
		VALUES (?, 1, 'dryer', ?, '[]')`, owner, stamp)
	guarded()
	assertSequenceWritesRejected(
		t,
		database,
		"evidence",
		`UPDATE automation_sequences SET due_at = activated_at`,
		`UPDATE automation_sequences SET started_at = 'b', due_at = 'b'`,
		`UPDATE automation_sequences SET completed_json = '[{},{},{},{},{},{},{},{}]'`,
		`UPDATE automation_sequences SET last_receive_order = 0`,
		`UPDATE automation_history SET sequence_evidence_json = '{}'`,
		`UPDATE automation_history SET run_source = 'sequence', run_matched_trigger_ids_json = '["dryer"]' WHERE kind = 'run'`,
	)
	exec(`DELETE FROM automations`)
	if scalar(`SELECT count(*) FROM automation_sequences`) != "0" {
		t.Fatal("deleting the Automation left sequence progress")
	}
	exec(`INSERT INTO automation_definition_revisions VALUES (?, 2, '{"triggers":[{"kind":"sequence"}]}')`, owner)
	guarded()
	exec(`DELETE FROM automation_definition_revisions WHERE revision = 2`)
	exec(`UPDATE automation_history SET skip_source = 'sequence', skip_matched_triggers_json = '[{"kind":"sequence"}]',
		sequence_evidence_json = '{"trigger_id":"dryer"}' WHERE kind = 'skip'`)
	guarded()
	assertSequenceWritesRejected(
		t,
		database,
		"sequence Skip",
		`UPDATE automation_history SET skip_reason = 'stale_fact' WHERE kind = 'skip'`,
		`UPDATE automation_history SET skip_matched_triggers_json = '[]' WHERE kind = 'skip'`,
		`UPDATE automation_history SET fact_previous_value_json = 'true' WHERE kind = 'skip'`,
		`UPDATE automation_history SET hold_trigger_id = 'dryer', hold_started_at = 'a', hold_due_at = 'b' WHERE kind = 'skip'`,
		`UPDATE automation_history SET parent_step_id = 'invoke' WHERE kind = 'skip'`,
	)
	exec(`UPDATE automation_history SET skip_source = 'manual', skip_matched_triggers_json = '[]',
		sequence_evidence_json = NULL WHERE kind = 'skip'`)
	exec(`UPDATE automation_history SET run_source = 'sequence', run_matched_trigger_ids_json = '["dryer"]',
		sequence_evidence_json = '{"trigger_id":"dryer"}' WHERE kind = 'run'`)
	guarded()
	exec(`UPDATE automation_history SET run_source = 'manual', run_matched_trigger_ids_json = '[]',
		sequence_evidence_json = NULL WHERE kind = 'run'`)
	if _, err = provider.DownTo(ctx, 35); err != nil {
		t.Fatal(err)
	}
	checkLegacy()
}

func assertSequenceWritesRejected(t *testing.T, database *sql.DB, description string, queries ...string) {
	t.Helper()
	for _, query := range queries {
		if _, err := database.ExecContext(t.Context(), query); err == nil {
			t.Fatalf("accepted invalid %s: %s", description, query)
		}
	}
}
