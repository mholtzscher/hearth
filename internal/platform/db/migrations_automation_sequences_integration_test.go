//go:build integration

package db_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

func TestAutomationSequenceMigrationConvertsHeldStateHistoryAndProgress(t *testing.T) {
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
	const start = "2026-12-21T00:00:01.000000000Z"
	const due = "2026-12-21T00:00:11.000000000Z"
	const confirmed = "2026-12-21T00:00:12.123456789Z"
	const stage = `{"entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab","comparisons":[` +
		`{"value_pointer":"","operator":"eq","operand":[18446744073709551619,1.230000000000000000001e+12,-0]}],"for_seconds":10}`
	const converted = `{"id":"dryer","kind":"sequence","stages":[` + stage + `]}`
	const cron = `{"id":"morning","kind":"cron","expression":"0 8 * * *"}`
	const prefix = `{"name":"Laundry","enabled":true,"triggers":[`
	const suffix = `],"steps":[{"id":"wait","kind":"delay","duration_ms":30000}]}`
	seedSequenceHistory(t, exec)

	const objects = `SELECT group_concat(sql, ';' ORDER BY name) FROM sqlite_schema
		WHERE tbl_name IN ('automation_history','automation_step_executions','automation_definition_revisions')
		AND type IN ('index','trigger')`
	before := scalar(objects)
	if _, err = provider.UpTo(ctx, 36); err != nil {
		t.Fatal(err)
	}
	check := func(query, want string) {
		t.Helper()
		if got := scalar(query); got != want {
			t.Fatalf("%s: got %s, want %s", query, got, want)
		}
	}
	check(objects, before)
	check(`SELECT count(*) FROM pragma_foreign_key_check`, "0")
	check(`SELECT count(*) FROM sqlite_schema WHERE name = 'automation_holds'`, "0")
	check(`SELECT count(*) FROM pragma_table_info('automation_history') WHERE name LIKE 'hold_%'`, "0")
	check(`SELECT definition_json FROM automation_definitions WHERE revision = 2`,
		prefix+cron+`,`+converted+`,`+strings.Replace(converted, "dryer", "washer", 1)+suffix)
	check(`SELECT definition_json FROM automation_definitions WHERE revision = 1`,
		strings.Replace(prefix, "true", "false", 1)+converted+suffix)
	check(`SELECT definition_json FROM automation_definition_revisions r JOIN automation_history h
		ON h.automation_id = r.automation_id AND h.definition_revision = r.revision WHERE run_source = 'sequence'`,
		prefix+converted+suffix)
	check(`SELECT skip_matched_triggers_json FROM automation_history WHERE skip_source = 'sequence'
		AND skip_reason = 'automation_busy'`, "["+converted+"]")
	check(`SELECT count(*) FROM automation_history WHERE run_source = 'manual' AND sequence_evidence_json IS NULL`, "1")
	check(`SELECT evidence_json FROM automation_step_executions JOIN automation_history ON run_id = id
		WHERE run_source = 'sequence' AND step_id = 'wait'`, `{"duration_ms":30000}`)
	const evidence = `{"trigger_id":"dryer","stages":[{"started_at":"` + start + `","due_at":"` + due +
		`","confirmed_at":"` + confirmed + `"}]}`
	check(`SELECT sequence_evidence_json FROM automation_history WHERE run_source = 'sequence'`, evidence)
	check(`SELECT sequence_evidence_json FROM automation_history WHERE skip_source = 'sequence'`, evidence)
	check(`SELECT group_concat(trigger_id || ':' || rearming || ':' || last_receive_order, ',' ORDER BY trigger_id)
		FROM automation_sequences WHERE revision = 2 AND started_at IS NULL AND due_at IS NULL
		AND deadline IS NULL AND completed_json = '[]' AND activated_at = '2026-12-21T00:00:00.000000000Z'`,
		"dryer:1:47,washer:0:48")
	assertSequenceWritesRejected(t, database, "progress",
		`UPDATE automation_sequences SET rearming = 2`,
		`UPDATE automation_sequences SET completed_json = '[{}]' WHERE rearming = 1`,
		`UPDATE automation_sequences SET started_at = 'a', due_at = 'b' WHERE rearming = 1`,
		`UPDATE automation_sequences SET due_at = activated_at`,
		`UPDATE automation_sequences SET started_at = 'b', due_at = 'b'`,
		`UPDATE automation_sequences SET completed_json = '[{},{},{},{},{},{},{},{}]'`,
		`UPDATE automation_sequences SET last_receive_order = 0`,
	)
	assertSequenceWritesRejected(t, database, "history",
		`UPDATE automation_history SET sequence_evidence_json = '{}' WHERE run_source = 'manual'`,
		`UPDATE automation_history SET sequence_evidence_json = NULL WHERE run_source = 'sequence'`,
		`UPDATE automation_history SET run_source = 'held_state' WHERE run_source = 'sequence'`,
		`UPDATE automation_history SET skip_reason = 'stale_fact' WHERE kind = 'skip'`,
		`UPDATE automation_history SET skip_matched_triggers_json = '[]' WHERE kind = 'skip'`,
		`UPDATE automation_history SET fact_previous_value_json = 'true' WHERE kind = 'skip'`,
		`UPDATE automation_history SET parent_step_id = 'invoke' WHERE kind = 'skip'`,
	)
	exec(`DELETE FROM automations`)
	check(`SELECT count(*) FROM automation_sequences`, "0")
	if _, err = provider.DownTo(ctx, 35); err == nil || !strings.Contains(err.Error(), "no lossless Down migration") {
		t.Fatalf("expected irreversible migration, got %v", err)
	}
}

func seedSequenceHistory(t *testing.T, exec func(string, ...any)) {
	t.Helper()
	const owner = "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const run = "arn_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const skip = "ask_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const stamp = "2026-12-21T00:00:00.000000000Z"
	const start = "2026-12-21T00:00:01.000000000Z"
	const due = "2026-12-21T00:00:11.000000000Z"
	const confirmed = "2026-12-21T00:00:12.123456789Z"
	const decision = `{"mode":"not_configured","bypass_requested":false}`
	const stage = `{"entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab","comparisons":[` +
		`{"value_pointer":"","operator":"eq","operand":[18446744073709551619,1.230000000000000000001e+12,-0]}],"for_seconds":10}`
	hold := `{"id":"dryer","kind":"held_state",` + stage[1:]
	const cron = `{"id":"morning","kind":"cron","expression":"0 8 * * *"}`
	const prefix = `{"name":"Laundry","enabled":true,"triggers":[`
	const suffix = `],"steps":[{"id":"wait","kind":"delay","duration_ms":30000}]}`
	const insertRevision = `INSERT INTO automation_definition_revisions VALUES (?, ?, ?)`
	exec(insertRevision, owner, 1, prefix+hold+suffix)
	exec(insertRevision, owner, 2, prefix+cron+`,`+hold+`,`+strings.Replace(hold, "dryer", "washer", 1)+suffix)
	exec(`INSERT INTO automations (id, revision, created_at, updated_at) VALUES (?, 2, ?, ?)`, owner, stamp, stamp)
	const disabled = "aut_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	exec(insertRevision, disabled, 1, strings.Replace(prefix, "true", "false", 1)+hold+suffix)
	exec(`INSERT INTO automations (id, revision, created_at, updated_at) VALUES (?, 1, ?, ?)`, disabled, stamp, stamp)
	exec(`INSERT INTO automation_holds (automation_id,revision,trigger_id,last_receive_order,phase,started_at,due_at)
		VALUES (?,2,'dryer',47,'consumed',NULL,NULL), (?,2,'washer',48,'pending',?,?)`, owner, owner, start, due)
	exec(`INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_matched_trigger_ids_json, condition_decision_json,
		hold_trigger_id, hold_started_at, hold_due_at
	) VALUES (?, ?, 'Laundry', 'run', 1, ?, 1, 'held_state', 'running', ?, '["dryer"]', ?, 'dryer', ?, ?)`,
		run, owner, confirmed, confirmed, decision, start, due)
	exec(`INSERT INTO automation_step_executions (run_id, step_id, sequence, kind, phase, started_at, evidence_json)
		VALUES (?, 'wait', 0, 'delay', 'running', ?, '{"duration_ms":30000}')`, run, confirmed)
	exec(`INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, skip_source, skip_reason,
		skip_matched_triggers_json, condition_decision_json, hold_trigger_id, hold_started_at, hold_due_at
	) VALUES (?, ?, 'Laundry', 'skip', 2, ?, 'held_state', 'automation_busy', ?, ?, 'dryer', ?, ?)`,
		skip, owner, confirmed, "["+hold+"]", decision, start, due)
	exec(`INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_completed_at, run_matched_trigger_ids_json, condition_decision_json
	) VALUES ('arn_01890f47-7a6b-7c4d-8e9f-0123456789ac', ?, 'Laundry', 'run', 1, ?, 1,
		'manual', 'succeeded', ?, ?, '[]', ?)`, owner, stamp, stamp, stamp, decision)
}

func TestAutomationSequenceMigrationRollsBackInvalidHistory(t *testing.T) {
	t.Parallel()
	for name, change := range map[string]string{
		"run match":   `run_matched_trigger_ids_json = '["washer"]' WHERE run_source = 'held_state'`,
		"run trigger": `hold_trigger_id = 'washer', run_matched_trigger_ids_json = '["washer"]' WHERE run_source = 'held_state'`,
		"skip match":  `hold_trigger_id = 'washer' WHERE kind = 'skip'`,
		"skip kind":   `skip_matched_triggers_json = json_set(skip_matched_triggers_json, '$[0].kind', 'cron') WHERE kind = 'skip'`,
		"skip length": `skip_matched_triggers_json = json_set(skip_matched_triggers_json, '$[0].for_seconds', 9) WHERE kind = 'skip'`,
		"duration":    `hold_due_at = '2026-12-21T00:00:11.000000001Z' WHERE run_source = 'held_state'`,
		"early":       `recorded_at = '2026-12-21T00:00:10.999999999Z' WHERE kind = 'skip'`,
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			ctx := t.Context()
			database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "invalid.db"), 35)
			provider, err := db.NewMigrationProvider(database)
			if err != nil {
				t.Fatal(err)
			}
			seedSequenceHistory(t, func(query string, args ...any) {
				if _, seedErr := database.ExecContext(ctx, query, args...); seedErr != nil {
					t.Fatal(seedErr)
				}
			})
			if _, err = database.ExecContext(ctx, "UPDATE automation_history SET "+change); err != nil {
				t.Fatal(err)
			}
			if _, err = provider.UpTo(ctx, 36); err == nil {
				t.Fatal("accepted invalid held-state history")
			}
			if version, versionErr := provider.GetDBVersion(ctx); versionErr != nil || version != 35 {
				t.Fatalf("version = %d, want 35: %v", version, versionErr)
			}
			assertSequenceRollback(t, database)
		})
	}
}

func assertSequenceRollback(t *testing.T, database *sql.DB) {
	t.Helper()
	var intact bool
	if err := database.QueryRowContext(t.Context(), `SELECT
				(SELECT count(*) FROM automation_history WHERE hold_trigger_id IS NOT NULL) = 2
				AND EXISTS (SELECT 1 FROM automation_step_executions JOIN automation_history ON run_id = id
					WHERE run_source = 'held_state' AND step_id = 'wait' AND phase = 'running')
				AND EXISTS (SELECT 1 FROM automation_holds WHERE phase = 'consumed' AND last_receive_order = 47)
				AND EXISTS (SELECT 1 FROM automation_holds WHERE phase = 'pending' AND last_receive_order = 48
					AND due_at = '2026-12-21T00:00:11.000000000Z')`).Scan(&intact); err != nil || !intact {
		t.Fatalf("v35 history, steps or progress lost: %v", err)
	}
}

func assertSequenceWritesRejected(t *testing.T, database *sql.DB, description string, queries ...string) {
	t.Helper()
	for _, query := range queries {
		if _, err := database.ExecContext(t.Context(), query); err == nil {
			t.Fatalf("accepted invalid %s: %s", description, query)
		}
	}
}

func TestAutomationSequenceMigrationFitsFullLegacyRevision(t *testing.T) {
	t.Parallel()
	database := dbtest.OpenAtVersion(t, filepath.Join(t.TempDir(), "full.db"), 35)
	provider, err := db.NewMigrationProvider(database)
	if err != nil {
		t.Fatal(err)
	}
	// Fill each comparison with a string operand, distributing the padding
	// across all 32 Triggers so no single operand dominates the definition.
	const owner = "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	const trigger = `{"id":"hold_%d","kind":"held_state","entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",` +
		`"comparisons":[{"value_pointer":"","operator":"eq","operand":"%s"}],"for_seconds":10}`
	const prefix = `{"name":"Full","enabled":true,"triggers":[`
	const suffix = `],"steps":[{"id":"wait","kind":"delay","duration_ms":30000}]}`
	var triggers [32]string
	for i := range triggers {
		triggers[i] = fmt.Sprintf(trigger, i, "")
	}
	padding := 131072 - len(prefix+strings.Join(triggers[:], ",")+suffix)
	for i := range triggers {
		n := padding / (len(triggers) - i)
		triggers[i] = fmt.Sprintf(trigger, i, strings.Repeat("x", n))
		padding -= n
	}
	raw := prefix + strings.Join(triggers[:], ",") + suffix
	if _, err = database.ExecContext(t.Context(), `INSERT INTO automation_definition_revisions
		(automation_id, revision, definition_json) VALUES (?, 1, ?)`, owner, raw); err != nil {
		t.Fatal(err)
	}
	if _, err = provider.UpTo(t.Context(), 36); err != nil {
		t.Fatal(err)
	}
	var size int
	if err = database.QueryRowContext(t.Context(), `SELECT length(CAST(definition_json AS BLOB))
		FROM automation_definition_revisions WHERE automation_id = ?`, owner).Scan(&size); err != nil {
		t.Fatal(err)
	}
	if size != 131424 {
		t.Fatalf("converted revision size = %d, want 131424", size)
	}
}
