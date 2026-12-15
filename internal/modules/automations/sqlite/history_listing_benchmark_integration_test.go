//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
)

// BenchmarkHistoryListing measures warm repository reads. Each synthetic history
// has 20,000 tied Runs sharing a 60 KiB definition and one Step per failed Run.
// Payload and plans use generated SQL outside the timed loop.
func BenchmarkHistoryListing(b *testing.B) {
	for _, density := range []struct {
		name   string
		stride int
	}{{"sparse", 40}, {"dense", 2}} {
		b.Run(density.name, func(b *testing.B) {
			database, parent := historyBenchmarkDatabase(b, density.stride)
			repository := automationssqlite.NewAutomationRepository(
				database, automations.Dependencies{}, automations.DiscardRunCompleted,
			)
			for _, after := range []bool{false, true} {
				for _, limit := range []int{1, 50, 200} {
					b.Run(fmt.Sprintf("plain/limit=%d/after=%t", limit, after), func(b *testing.B) {
						benchmarkPlainPage(b, database, repository, parent, limit, after)
					})
					if limit == 1 {
						continue
					}
					for _, filter := range []automations.ActivityFilter{"all", "problems"} {
						b.Run(fmt.Sprintf("%s/limit=%d/after=%t", filter, limit, after), func(b *testing.B) {
							benchmarkActivityPage(b, database, repository, parent, limit, after, filter, density.stride)
						})
					}
				}
			}
		})
	}
}

func benchmarkPlainPage(
	b *testing.B,
	database *sql.DB,
	repository *automationssqlite.AutomationRepository,
	parent automations.AutomationID,
	limit int,
	after bool,
) {
	params, wantID := historyBenchmarkPage(parent, limit, after, 1)
	payload := historyListingPayload(b, database, params)
	b.ReportAllocs()
	for b.Loop() {
		page, err := repository.ListHistory(b.Context(), params)
		if err != nil || len(page.Items) != limit || !page.HasMore || page.Items[0].ID != wantID {
			b.Fatalf("plain listing = %d items, more=%t, %v", len(page.Items), page.HasMore, err)
		}
	}
	b.ReportMetric(float64(payload), "db_payload_B/op")
}

func benchmarkActivityPage(
	b *testing.B,
	database *sql.DB,
	repository *automationssqlite.AutomationRepository,
	parent automations.AutomationID,
	limit int,
	after bool,
	filter automations.ActivityFilter,
	failureStride int,
) {
	stride := 1
	if filter == automations.ActivityFilterProblems {
		stride = failureStride
	}
	params, wantID := historyBenchmarkPage(parent, limit, after, stride)
	params.Filter = filter
	sample, sampleErr := repository.ListHistory(b.Context(), params)
	if sampleErr != nil {
		b.Fatal(sampleErr)
	}
	var ids []string
	for _, item := range sample.Items {
		if run, ok := item.Body.(automations.RunHistorySummary); ok && run.Context != nil {
			ids = append(ids, item.ID)
		}
	}
	payload := activityListingPayload(b, database, params, ids)
	b.ReportAllocs()
	for b.Loop() {
		page, err := repository.ListHistory(b.Context(), params)
		if err != nil || len(page.Items) != limit || !page.HasMore || page.Items[0].ID != wantID ||
			(page.Counts == nil) != after {
			b.Fatalf("activity = %d items, more=%t, %v", len(page.Items), page.HasMore, err)
		}
		if run, ok := page.Items[0].Body.(automations.RunHistorySummary); !ok ||
			(filter == automations.ActivityFilterProblems && run.Context == nil) {
			b.Fatalf("unexpected activity summary: %+v", page.Items[0].Body)
		}
	}
	b.ReportMetric(float64(payload), "db_payload_B/op")
}

func historyBenchmarkPage(
	parent automations.AutomationID,
	limit int,
	continuation bool,
	stride int,
) (automations.ListHistoryParams, string) {
	params := automations.ListHistoryParams{AutomationID: parent, Limit: limit}
	const format = "arn_00000000-0000-7000-8000-%012d"
	first := 20000
	if continuation {
		at := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
		first -= stride * limit
		cursor := fmt.Sprintf(format, first+stride)
		params.BeforeRecordedAt, params.BeforeID = &at, &cursor
	}
	return params, fmt.Sprintf(format, first)
}

func historyBenchmarkDatabase(b *testing.B, stride int) (*sql.DB, automations.AutomationID) {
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
		string(parent), migrationTimestamp, stride, stride, migrationTimestamp, migrationTimestamp)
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

// historyQueryCapture observes the actual generated query without maintaining a
// second projection in the benchmark or its payload calculation.
type historyQueryCapture struct {
	*sql.DB

	query string
	args  []any
}

func (capture *historyQueryCapture) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	capture.query, capture.args = query, args
	return capture.DB.QueryContext(ctx, query, args...)
}

func (capture *historyQueryCapture) QueryRowContext(ctx context.Context, query string, args ...any) *sql.Row {
	capture.query, capture.args = query, args
	return capture.DB.QueryRowContext(ctx, query, args...)
}

func activityListingPayload(
	b *testing.B,
	database *sql.DB,
	params automations.ListHistoryParams,
	ids []string,
) int {
	b.Helper()
	capture := &historyQueryCapture{DB: database}
	queries := dbsqlc.New(capture)
	var payload int
	if params.BeforeID == nil {
		_, err := queries.CountActivity(b.Context(), dbsqlc.CountActivityParams{
			AutomationID: string(params.AutomationID),
		})
		if err != nil {
			b.Fatal(err)
		}
		payload += capture.payload(b, 1)
		_, err = queries.ListActivityFirstPage(b.Context(), dbsqlc.ListActivityFirstPageParams{
			AutomationID: string(params.AutomationID), ActivityFilter: string(params.Filter),
			PageLimit: int64(params.Limit + 1),
		})
		if err != nil {
			b.Fatal(err)
		}
	} else {
		_, err := queries.ListActivityAfter(b.Context(), dbsqlc.ListActivityAfterParams{
			AutomationID: string(params.AutomationID), ActivityFilter: string(params.Filter),
			PageLimit:  int64(params.Limit + 1),
			RecordedAt: migrationTimestamp, ID: *params.BeforeID,
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	payload += capture.payload(b, params.Limit+1)
	_, err := queries.ListActivityExecutionEvidence(b.Context(), dbsqlc.ListActivityExecutionEvidenceParams{
		RunIds: ids,
	})
	if err != nil {
		b.Fatal(err)
	}
	return payload + capture.payload(b, len(ids))
}

func (capture *historyQueryCapture) logPlan(b *testing.B) {
	b.Helper()
	rows, err := capture.DB.QueryContext(b.Context(), "EXPLAIN QUERY PLAN "+capture.query, capture.args...)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	for rows.Next() {
		var id, parent, unused int
		var detail string
		if err = rows.Scan(&id, &parent, &unused, &detail); err != nil {
			b.Fatal(err)
		}
		name, _, _ := strings.Cut(capture.query, "\n")
		b.Logf("%s: %s", name, detail)
	}
	if err = rows.Err(); err != nil {
		b.Fatal(err)
	}
}

func historyListingPayload(b *testing.B, database *sql.DB, params automations.ListHistoryParams) int {
	b.Helper()
	capture := &historyQueryCapture{DB: database}
	queries := dbsqlc.New(capture)
	if params.BeforeID == nil {
		if _, err := queries.ListHistoryFirstPage(b.Context(), dbsqlc.ListHistoryFirstPageParams{
			AutomationID: string(params.AutomationID), Limit: int64(params.Limit + 1),
		}); err != nil {
			b.Fatal(err)
		}
	} else if _, err := queries.ListHistoryAfter(b.Context(), dbsqlc.ListHistoryAfterParams{
		AutomationID: string(params.AutomationID), RecordedAt: migrationTimestamp,
		ID: *params.BeforeID, PageLimit: int64(params.Limit + 1),
	}); err != nil {
		b.Fatal(err)
	}
	return capture.payload(b, params.Limit+1)
}

func (capture *historyQueryCapture) payload(b *testing.B, expected int) int {
	b.Helper()
	capture.logPlan(b)
	rows, err := capture.DB.QueryContext(b.Context(), capture.query, capture.args...)
	if err != nil {
		b.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		b.Fatal(err)
	}
	values, targets := make([]any, len(columns)), make([]any, len(columns))
	for i := range targets {
		targets[i] = &values[i]
	}
	var payload, count int
	for rows.Next() {
		if err = rows.Scan(targets...); err != nil {
			b.Fatal(err)
		}
		count++
		for _, value := range values {
			switch value := value.(type) {
			case string:
				payload += len(value)
			case int64:
				payload += 8
			case nil:
			default:
				b.Fatalf("unexpected SQLite value %T", value)
			}
		}
	}
	if err = rows.Err(); err != nil || count != expected {
		b.Fatalf("payload read: rows=%d, %v", count, err)
	}
	return payload
}
