//go:build integration

package sqlite_test

import (
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
)

// BenchmarkHistoryListing measures warm first-page reads over 20,000 tied Runs
// sharing a 60 KiB definition. Every 40th Run has one failed Command Step.
func BenchmarkHistoryListing(b *testing.B) {
	database, parent := historyBenchmarkDatabase(b)
	repository := automationssqlite.NewAutomationRepository(
		database, automations.Dependencies{}, automations.DiscardRunCompleted,
	)
	for _, test := range []struct {
		name   string
		filter automations.ActivityFilter
		limit  int
		last   int
	}{
		{"sparse/plain/limit=1/after=false", "", 1, 20000},
		{"sparse/all/limit=50/after=false", automations.ActivityFilterAll, 50, 19951},
		{"sparse/problems/limit=50/after=false", automations.ActivityFilterProblems, 50, 18040},
	} {
		b.Run(test.name, func(b *testing.B) {
			params := automations.ListHistoryParams{AutomationID: parent, Filter: test.filter, Limit: test.limit}
			wantLast := fmt.Sprintf("arn_00000000-0000-7000-8000-%012d", test.last)
			b.ReportAllocs()
			for b.Loop() {
				page, err := repository.ListHistory(b.Context(), params)
				if err != nil {
					b.Fatal(err)
				}
				if len(page.Items) != test.limit || !page.HasMore {
					b.Fatalf("got %d items, more=%t", len(page.Items), page.HasMore)
				}
				if last := page.Items[test.limit-1].ID; last != wantLast {
					b.Fatalf("last ID = %s, want %s", last, wantLast)
				}
			}
		})
	}
}

func historyBenchmarkDatabase(b *testing.B) (*sql.DB, automations.AutomationID) {
	b.Helper()
	database, err := platformdb.Open(b.Context(), filepath.Join(b.TempDir(), "history.db"))
	if err != nil {
		b.Fatal(err)
	}
	b.Cleanup(func() { _ = database.Close() })
	if err = platformdb.Migrate(b.Context(), database); err != nil {
		b.Fatal(err)
	}
	parent := automations.AutomationID("aut_00000000-0000-7000-8000-000000000001")
	entity := devices.EntityID("ent_00000000-0000-7000-8000-000000000001")
	snapshot, err := automations.EncodeDefinition(automations.Definition{
		Name:    "Large retained snapshot",
		Enabled: true,
		Triggers: []automations.Trigger{
			{ID: "event", Body: automations.EntityEventTrigger{EntityID: entity, EventName: "pressed"}},
		},
		Steps: []automations.Step{{ID: "command", Body: automations.CommandStep{
			EntityID: entity, OperationName: devices.OperationNameSet,
			Parameters: literal(`{"value":"` + strings.Repeat("x", 60*1024) + `"}`),
		}}},
	})
	if err != nil {
		b.Fatal(err)
	}
	if _, err = database.ExecContext(b.Context(), `INSERT INTO automation_definition_revisions
		(automation_id, revision, definition_json) VALUES (?, 7, ?)`, string(parent), string(snapshot)); err != nil {
		b.Fatal(err)
	}
	_, err = database.ExecContext(b.Context(), `WITH RECURSIVE entries(n) AS (
		VALUES(1) UNION ALL SELECT n + 1 FROM entries WHERE n < 20000
	) INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at,
		definition_revision, run_source, run_status, run_failure_code, run_started_at, run_completed_at,
		run_matched_trigger_ids_json, condition_decision_json
	) SELECT printf('arn_00000000-0000-7000-8000-%012d', n), ?, 'Large retained snapshot',
		'run', 7, ?, 7, 'manual', CASE WHEN n % ? = 0 THEN 'failed' ELSE 'succeeded' END,
		CASE WHEN n % ? = 0 THEN 'invalid_value' END, ?, ?, '[]',
		'{"mode":"not_configured","bypass_requested":false}' FROM entries`,
		string(parent), migrationTimestamp, 40, 40, migrationTimestamp, migrationTimestamp)
	if err != nil {
		b.Fatal(err)
	}
	_, err = database.ExecContext(b.Context(), `INSERT INTO automation_step_executions
		(run_id, step_id, sequence, kind, phase, started_at, completed_at, evidence_json)
		SELECT id, 'command', 0, 'command', 'failed', run_started_at, run_completed_at, ?
		FROM automation_history WHERE run_status = 'failed'`, failedCommandEvidence)
	if err != nil {
		b.Fatal(err)
	}
	return database, parent
}
