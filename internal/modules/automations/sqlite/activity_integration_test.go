//go:build integration

package sqlite_test

import (
	"errors"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
)

func TestActivityFiltersBeforePagingAndCountsAllOutcomes(t *testing.T) {
	t.Parallel()
	db := openAutomationDatabase(t)
	repo := newAutomationRepository(t, db)
	parent := newAutomationIDString(t)
	at := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	insertRetainedHistoryRun(t, db, newAutomationIDString(t), "failed", at.Add(time.Hour))
	failed := insertRetainedHistoryRun(t, db, parent, "failed", at.Add(time.Second))
	stopped := insertRetainedHistoryRun(t, db, parent, "interrupted", at)
	running := insertRetainedHistoryRun(t, db, parent, "running", at)
	busy := insertRetainedHistorySkip(t, db, parent, at)
	stale := insertRetainedHistorySkip(t, db, parent, at)
	unknown := insertRetainedHistorySkip(t, db, parent, at)
	blocked := insertRetainedHistorySkip(t, db, parent, at)
	mustExec(t, db, `UPDATE automation_history SET skip_reason = 'stale_fact' WHERE id = ?`, stale)
	mustExec(t, db, `UPDATE automation_history SET skip_reason = 'conditions_unknown',
		condition_mode = 'evaluated', condition_result = 'unknown' WHERE id = ?`, unknown)
	mustExec(t, db, `UPDATE automation_history SET skip_reason = 'conditions_false',
		condition_mode = 'evaluated', condition_result = 'false' WHERE id = ?`, blocked)
	var completed []string
	for range 50 {
		completed = append(completed, insertRetainedHistoryRun(t, db, parent, "succeeded", at.Add(time.Minute)))
	}
	desc := func(ids ...string) []string {
		slices.Sort(ids)
		slices.Reverse(ids)
		return ids
	}
	desc(completed...)
	counts := automations.ActivityCounts{All: 57, Problems: 5, Completed: 50, Skipped: 4, Running: 1}
	for filter, want := range map[automations.ActivityFilter][]string{
		"all":       slices.Concat(completed, []string{failed}, desc(stopped, running, busy, stale, unknown, blocked)),
		"problems":  slices.Concat([]string{failed}, desc(stopped, busy, stale, unknown)),
		"completed": completed,
		"skipped":   desc(busy, stale, unknown, blocked),
		"running":   {running},
	} {
		assertActivityPages(t, repo, automations.AutomationID(parent), filter, want, counts)
	}
}

func assertActivityPages(
	t *testing.T,
	repo *automationssqlite.AutomationRepository,
	parent automations.AutomationID,
	filter automations.ActivityFilter,
	want []string,
	counts automations.ActivityCounts,
) {
	t.Helper()
	params := automations.ListHistoryParams{Filter: filter, AutomationID: parent, Limit: 2}
	size := 2
	if filter == automations.ActivityFilterAll {
		params.Limit = 0 // Default page ends immediately before the failure.
		size = 50
	}
	for len(want) > 0 {
		page, err := repo.ListHistory(t.Context(), params)
		if err != nil {
			t.Fatal(err)
		}
		if params.BeforeID == nil {
			if page.Counts == nil || *page.Counts != counts {
				t.Fatalf("%s counts = %+v", filter, page.Counts)
			}
		} else if page.Counts != nil {
			t.Fatalf("%s continuation counts = %+v", filter, page.Counts)
		}
		size = min(size, len(want))
		if len(page.Items) != size || page.HasMore != (size < len(want)) {
			t.Fatalf("%s: got %d items, more=%t, want %d of %d", filter, len(page.Items), page.HasMore, size, len(want))
		}
		for i, item := range page.Items {
			if item.ID != want[i] {
				t.Fatalf("%s item %d = %s, want %s", filter, i, item.ID, want[i])
			}
		}
		last := page.Items[size-1]
		params.BeforeRecordedAt, params.BeforeID = &last.RecordedAt, &last.ID
		want = want[size:]
	}
}

const failedCommandEvidence = `{"value_failure":{"failure_code":"invalid_value"}}`

func TestActivityUsesOnlyRecordedRunAndExecutionEvidence(t *testing.T) {
	t.Parallel()
	db := openAutomationDatabase(t)
	repo := newAutomationRepository(t, db)
	parent := newAutomationIDString(t)
	at := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	failed := insertRetainedHistoryRun(t, db, parent, "failed", at)
	mustExec(t, db, `UPDATE automation_history SET run_completed_at = '2026-09-01T00:00:12.000000000Z'
		WHERE id = ?`, failed)
	mustExec(t, db, `INSERT INTO automation_step_executions
		(run_id, step_id, sequence, kind, phase, started_at, completed_at, evidence_json)
		VALUES (?, 'send', 0, 'command', 'failed', ?, ?, ?),
			(?, 'later', 1, 'delay', 'succeeded', ?, ?, '{}')`,
		failed, migrationTimestamp, migrationTimestamp, failedCommandEvidence,
		failed, migrationTimestamp, migrationTimestamp)
	running := insertRetainedHistoryRun(t, db, parent, "running", at)
	seedRetainedRunChildren(t, db, running)
	missing := insertRetainedHistoryRun(t, db, parent, "failed", at)
	other := insertRetainedHistoryRun(t, db, parent, "failed", at)
	mustExec(t, db, `INSERT INTO automation_step_executions
		(run_id, step_id, sequence, kind, phase, started_at, completed_at, evidence_json)
		VALUES (?, 'notify', 0, 'notification', 'failed', ?, ?, ?)`,
		other, migrationTimestamp, migrationTimestamp, failedCommandEvidence)
	skip := insertRetainedHistorySkip(t, db, parent, at)
	want := map[string]automations.ActivityContext{
		failed: "command_failed", running: "waiting", missing: "", other: "", skip: "",
	}
	for _, code := range []string{"core_stopping", "core_restarted", "executor_fault", "unrecognized"} {
		id := insertRetainedHistoryRun(t, db, parent, "interrupted", at)
		mustExec(t, db, `UPDATE automation_history SET run_failure_code = ? WHERE id = ?`, code, id)
		want[id] = automations.ActivityContext(code)
		if code == "unrecognized" {
			want[id] = ""
		}
	}
	params := automations.ListHistoryParams{
		Filter: automations.ActivityFilterAll, AutomationID: automations.AutomationID(parent),
	}
	page, err := repo.ListHistory(t.Context(), params)
	if err != nil || len(page.Items) != len(want) {
		t.Fatalf("got %d items, %v", len(page.Items), err)
	}
	assertActivityEvidence(t, page, want, skip, failed, running, at)
}

func assertActivityEvidence(
	t *testing.T,
	page automations.HistoryPage,
	want map[string]automations.ActivityContext,
	skip, failed, running string,
	at time.Time,
) {
	t.Helper()
	for _, item := range page.Items {
		code, found := want[item.ID]
		if !found {
			t.Fatalf("unexpected item %s", item.ID)
		}
		delete(want, item.ID)
		if item.ID == skip {
			if _, ok := item.Body.(automations.SkipHistorySummary); !ok {
				t.Fatalf("Skip has body %T", item.Body)
			}
			continue
		}
		run, ok := item.Body.(automations.RunHistorySummary)
		if !ok || (run.Context == nil) != (code == "") || (run.Context != nil && *run.Context != code) {
			t.Fatalf("item %s: body %+v, want context %q", item.ID, item.Body, code)
		}
		if run.StartedAt == nil || !run.StartedAt.Equal(at) || (run.CompletedAt == nil) != (item.ID == running) {
			t.Fatalf("item %s: start %v, end %v", item.ID, run.StartedAt, run.CompletedAt)
		}
		if item.ID == failed && !run.CompletedAt.Equal(at.Add(12*time.Second)) {
			t.Fatalf("failed Run finished at %v", run.CompletedAt)
		}
	}
}

func TestActivityEmptyAndInvalidReads(t *testing.T) {
	t.Parallel()
	db := openAutomationDatabase(t)
	repo := newAutomationRepository(t, db)
	params := automations.ListHistoryParams{
		Filter: automations.ActivityFilterProblems, AutomationID: automations.AutomationID(newAutomationIDString(t)),
	}
	page, err := repo.ListHistory(t.Context(), params)
	if err != nil || page.Items == nil || len(page.Items) != 0 || page.HasMore ||
		page.Counts == nil || *page.Counts != (automations.ActivityCounts{}) {
		t.Fatalf("empty page = %+v, %v", page, err)
	}
	at := time.Date(2026, time.September, 1, 0, 0, 0, 0, time.UTC)
	id := insertRetainedHistoryRun(t, db, string(params.AutomationID), "failed", at)
	mustExec(t, db, `UPDATE automation_history SET run_started_at = 'invalid' WHERE id = ?`, id)
	_, err = repo.ListHistory(t.Context(), params)
	if err == nil || errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("stored timestamp error = %v", err)
	}
	// Plain history must not query executions even for a failed Run.
	mustExec(t, db, "DROP TABLE automation_step_executions")
	plain, err := repo.ListHistory(t.Context(), automations.ListHistoryParams{AutomationID: params.AutomationID})
	if err != nil || len(plain.Items) != 1 || plain.Items[0].ID != id || plain.Counts != nil {
		t.Fatalf("plain page = %+v, %v", plain, err)
	}
	run, ok := plain.Items[0].Body.(automations.RunHistorySummary)
	if !ok || run.StartedAt != nil || run.CompletedAt != nil || run.Context != nil {
		t.Fatalf("plain summary = %+v", plain.Items[0].Body)
	}
	params.BeforeID = &id
	if _, err = repo.ListHistory(t.Context(), params); !errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("partial cursor error = %v", err)
	}
}
