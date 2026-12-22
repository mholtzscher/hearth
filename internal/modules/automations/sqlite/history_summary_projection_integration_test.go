//go:build integration

package sqlite_test

import (
	"context"
	"database/sql"
	"fmt"
	"reflect"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/automations/sqlite/dbsqlc"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestHistoryListingProjectsOnlySummaryColumns(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	capture := &historyQueryCapture{DB: database}
	queries := dbsqlc.New(capture)
	for _, continuation := range []bool{false, true} {
		if continuation {
			_, err := queries.ListHistoryAfter(t.Context(), dbsqlc.ListHistoryAfterParams{PageLimit: 1})
			if err != nil {
				t.Fatal(err)
			}
		} else if _, err := queries.ListHistoryFirstPage(t.Context(), dbsqlc.ListHistoryFirstPageParams{PageLimit: 1}); err != nil {
			t.Fatal(err)
		}
		columns := historyQueryColumns(t, capture)
		want := []string{
			"id", "automation_id", "automation_name", "kind", "revision", "recorded_at",
			"run_status", "run_source", "skip_reason", "skip_source",
			"fact_id", "fact_family", "fact_entity_id", "fact_variant", "fact_causation_id",
			"fact_value_json", "fact_previous_value_json", "fact_emitted_at",
			"condition_mode", "condition_result", "condition_bypassed",
			"parent_automation_id", "parent_run_id", "parent_step_id",
			"run_started_at", "run_completed_at", "run_failure_code", "sequence_evidence_json",
		}
		if !slices.Equal(columns, want) {
			t.Fatalf("after=%t selected columns = %v, want %v", continuation, columns, want)
		}
	}
}

// historyQueryCapture records the query for the summary projection test.
type historyQueryCapture struct {
	*sql.DB

	query string
	args  []any
}

func (capture *historyQueryCapture) QueryContext(ctx context.Context, query string, args ...any) (*sql.Rows, error) {
	capture.query, capture.args = query, args
	return capture.DB.QueryContext(ctx, query, args...)
}

func historyQueryColumns(t *testing.T, capture *historyQueryCapture) []string {
	t.Helper()
	rows, err := capture.DB.QueryContext(t.Context(), capture.query, capture.args...)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = rows.Close() }()
	columns, err := rows.Columns()
	if err != nil {
		t.Fatal(err)
	}
	if err = rows.Err(); err != nil {
		t.Fatal(err)
	}
	return columns
}

func TestHistoryProjectionPreservesSummaryValuesOnBothPages(t *testing.T) {
	t.Parallel()
	for _, outcome := range []string{"running", "conditions_false"} {
		t.Run("invocation/"+outcome, func(t *testing.T) {
			t.Parallel()
			assertProjectionSummaryPages(t, "invocation", outcome)
		})
	}
	for _, source := range []string{"manual", "observation", "event", "sequence", "schedule"} {
		for _, outcome := range []string{"running", "succeeded", "failed", "interrupted", "automation_busy", "stale_fact", "conditions_false", "conditions_unknown", "bypassed"} {
			if (source == "manual" && (outcome == "automation_busy" || outcome == "stale_fact")) ||
				(source != "manual" && outcome == "bypassed") ||
				((source == "schedule" || source == "sequence") && outcome == "stale_fact") {
				continue
			}
			t.Run(source+"/"+outcome, func(t *testing.T) {
				t.Parallel()
				assertProjectionSummaryPages(t, source, outcome)
			})
		}
	}
}

func assertProjectionSummaryPages(t *testing.T, source, outcome string) {
	t.Helper()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	parent := newAutomationIDString(t)
	want := insertProjectionSummary(t, database, parent, source, outcome)
	params := automations.ListHistoryParams{AutomationID: automations.AutomationID(parent), Limit: 1}
	for _, continuation := range []bool{false, true} {
		if continuation {
			at, cursor := want.RecordedAt.Add(time.Hour), newRunIDString(t)
			params.BeforeRecordedAt, params.BeforeID = &at, &cursor
		}
		page, err := repository.ListHistory(t.Context(), params)
		if err != nil || len(page.Items) != 1 || page.HasMore || page.Counts != nil {
			t.Fatalf("after=%t page = %#v, %v", continuation, page, err)
		}
		if !reflect.DeepEqual(page.Items[0], want) {
			t.Fatalf("after=%t summary = %#v, want %#v", continuation, page.Items[0], want)
		}
	}
}

func insertProjectionSummary(
	t *testing.T,
	database *sql.DB,
	parent, source, outcome string,
) automations.HistorySummary {
	t.Helper()
	at, err := time.Parse(time.RFC3339Nano, migrationTimestamp)
	if err != nil {
		t.Fatal(err)
	}
	want := automations.HistorySummary{
		AutomationID: automations.AutomationID(parent), AutomationName: "Retained summary", Revision: 9,
		RecordedAt: at, Cause: automations.ManualCause{}, ConditionSummary: automations.NotConfiguredSummary{},
	}
	var factID, family, entity, variant, causation, value, previous, emitted, sequence any
	var parentAutomation, parentRun, parentStep any
	switch source {
	case "invocation":
		cause := automations.InvocationCause{
			ParentAutomationID: automations.AutomationID(newAutomationIDString(t)),
			ParentRunID:        automations.RunID(newRunIDString(t)),
			ParentStepID:       "call_child",
		}
		want.Cause = cause
		parentAutomation, parentRun, parentStep = cause.ParentAutomationID, cause.ParentRunID, cause.ParentStepID
	case "observation", "event":
		factID, entity, emitted = newFactIDString(t), string(newEntityID(t)), migrationTimestamp
		if source == "observation" {
			family, variant, causation, value, previous = "observation", "applied", newObservationIDString(
				t,
			), `{"level":7}`, `null`
			want.Cause = automations.DeviceFactCause{Fact: automations.ObservationFact{
				FactID: devices.DeviceFactID(factID.(string)), EntityID: devices.EntityID(entity.(string)),
				ObservationID: devices.ObservationID(causation.(string)), Disposition: devices.DispositionApplied,
				Value: devices.Value(`{"level":7}`), PreviousValue: devices.Value(`null`), EmittedAt: at,
			}}
		} else {
			eventID, idErr := devices.NewEntityEventID()
			if idErr != nil {
				t.Fatal(idErr)
			}
			family, variant, causation = "entity_event", "pressed", string(eventID)
			want.Cause = automations.DeviceFactCause{Fact: automations.EntityEventFact{
				FactID: devices.DeviceFactID(factID.(string)), EntityID: devices.EntityID(entity.(string)),
				EventID: eventID, Name: "pressed", EmittedAt: at,
			}}
		}
		source = "device_fact"
	case "sequence":
		sequence = `{"trigger_id":"timer","stages":[{"started_at":"2026-08-31T23:59:00Z",
			"due_at":"2026-09-01T00:00:00Z","confirmed_at":"2026-09-01T00:00:00Z"}]}`
		want.Cause = automations.SequenceCause{Evidence: automations.SequenceEvidence{
			TriggerID: "timer",
			Stages:    []automations.StageEvidence{{StartedAt: at.Add(-time.Minute), DueAt: at, ConfirmedAt: at}},
		}}
	case "schedule":
		want.Cause = automations.ScheduleCause{}
	}
	kind, mode, bypass := "run", "not_configured", 0
	var result, definitionRevision, runSource, status, failure, started, completed, matched, skipSource, reason, triggers any
	definitionRevision, runSource, status, started, completed, matched = 9, source, outcome, migrationTimestamp, migrationTimestamp, `["cron"]`
	if source == "invocation" {
		matched = "[]"
	}
	want.ID, want.Body = newRunIDString(t), automations.RunHistorySummary{Status: automations.RunStatus(outcome)}
	switch outcome {
	case "running":
		completed = nil
	case "failed", "interrupted":
		failure = "retained_failure"
	case "succeeded":
		mode, result, want.ConditionSummary = "evaluated", "true", automations.EvaluatedSummary{
			Result: automations.ConditionTrue,
		}
	case "bypassed":
		status, mode, bypass = "succeeded", "bypassed", 1
		want.Body, want.ConditionSummary = automations.RunHistorySummary{
			Status: automations.RunSucceeded,
		}, automations.BypassedSummary{}
	default:
		kind, skipSource, reason, triggers = "skip", source, outcome, `[{"id":"cron","kind":"cron","expression":"* * * * *"}]`
		if source == "manual" || source == "invocation" {
			triggers = `[]`
		}
		definitionRevision, runSource, status, started, completed, matched = nil, nil, nil, nil, nil, nil
		want.ID, want.Body = newSkipIDString(t), automations.SkipHistorySummary{Reason: automations.SkipReason(outcome)}
		mode, want.ConditionSummary = "not_evaluated", automations.NotEvaluatedSummary{}
		switch outcome {
		case "conditions_false":
			mode, result, want.ConditionSummary = "evaluated", "false", automations.EvaluatedSummary{
				Result: automations.ConditionFalse,
			}
		case "conditions_unknown":
			mode, result, want.ConditionSummary = "evaluated", "unknown", automations.EvaluatedSummary{
				Result: automations.ConditionUnknown,
			}
		}
	}
	decision := fmt.Sprintf(`{"mode":%q,"bypass_requested":%t}`, mode, bypass == 1)
	if kind == "run" {
		insertDefinitionRevision(t, database, parent, 9, `{"triggers":[{"id":"cron","kind":"cron"}]}`)
	}
	mustExec(
		t,
		database,
		`INSERT INTO automation_history (
		id, automation_id, automation_name, revision, recorded_at, kind,
		fact_id, fact_family, fact_entity_id, fact_variant, fact_causation_id, fact_value_json, fact_previous_value_json, fact_emitted_at,
		sequence_evidence_json, parent_automation_id, parent_run_id, parent_step_id,
		definition_revision, run_source, run_status, run_failure_code, run_started_at, run_completed_at, run_matched_trigger_ids_json,
		skip_source, skip_reason, skip_matched_triggers_json, condition_mode, condition_result, condition_bypassed, condition_decision_json
	) VALUES (?, ?, 'Retained summary', 9, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		want.ID,
		parent,
		migrationTimestamp,
		kind,
		factID,
		family,
		entity,
		variant,
		causation,
		value,
		previous,
		emitted,
		sequence,
		parentAutomation,
		parentRun,
		parentStep,
		definitionRevision,
		runSource,
		status,
		failure,
		started,
		completed,
		matched,
		skipSource,
		reason,
		triggers,
		mode,
		result,
		bypass,
		decision,
	)
	return want
}

func TestHistoryProjectionRejectsContradictoryProvenanceOnBothPages(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ source, assignment string }{
		{"manual", "run_status = 'unknown'"},
		{"manual", "revision = 0"},
		{"manual", "recorded_at = '0000'"},
		{"manual", "fact_previous_value_json = 'null'"},
		{"manual", "fact_family = 'observation'"},
		{"manual", "sequence_evidence_json = '{}'"},
		{"manual", "run_source = 'device_fact'"},
		{"manual", "run_source = 'sequence'"},
		{"sequence", "sequence_evidence_json = json_set(sequence_evidence_json, '$.stages', json('[]'))"},
		{"sequence", "sequence_evidence_json = json_set(sequence_evidence_json, '$.stages[0].due_at', 'invalid')"},
		{"sequence", "sequence_evidence_json = json_set(sequence_evidence_json, '$.deadline', '2026-09-01T00:00:10Z')"},
		{"sequence", "parent_step_id = 'call_child'"},
		{"manual", "run_source = 'schedule', condition_mode = 'bypassed', condition_bypassed = 1"},
		{"manual", "run_source = 'schedule', condition_mode = 'evaluated', condition_result = 'false'"},
		{"manual", "condition_mode = 'evaluated', condition_result = NULL"},
		{"manual", "condition_mode = 'not_configured', condition_result = 'true'"},
		{"manual", "condition_mode = 'bypassed', condition_bypassed = 0"},
		{"manual", "condition_mode = 'not_configured', condition_bypassed = 1"},
	} {
		t.Run(test.assignment, func(t *testing.T) {
			t.Parallel()
			database := openAutomationDatabase(t)
			repository := newAutomationRepository(t, database)
			parent := newAutomationIDString(t)
			var id string
			if test.source == "sequence" {
				id = insertProjectionSummary(t, database, parent, "sequence", "running").ID
			} else {
				id = insertRetainedHistoryRun(t, database, parent, "succeeded", admissionNow)
			}
			// Simulate persisted corruption that bypassed normal write constraints.
			mustExec(t, database, "PRAGMA ignore_check_constraints = ON")
			mustExec(t, database, "DROP TRIGGER automation_schedule_history_update")
			mustExec(t, database, "UPDATE automation_history SET "+test.assignment+" WHERE id = ?", id)
			params := automations.ListHistoryParams{AutomationID: automations.AutomationID(parent), Limit: 10}
			for _, continuation := range []bool{false, true} {
				if continuation {
					at, cursor := admissionNow.Add(time.Hour), newRunIDString(t)
					params.BeforeRecordedAt, params.BeforeID = &at, &cursor
				}
				_, err := repository.ListHistory(t.Context(), params)
				if !isStoredCorruption(err) {
					t.Fatalf("after=%t corruption error = %v", continuation, err)
				}
			}
		})
	}
}

func TestHistoryProjectionIgnoresMalformedDetailDocuments(t *testing.T) {
	t.Parallel()
	for _, test := range []struct{ kind, assignment string }{
		{"run", "definition_json = '{}'"},
		{"run", "run_matched_trigger_ids_json = '[7]'"},
		{"skip", "skip_matched_triggers_json = '[7]'"},
		{"run", "condition_decision_json = '{}'"},
		{"skip", "condition_decision_json = '{}'"},
	} {
		t.Run(test.assignment+"/"+test.kind, func(t *testing.T) {
			t.Parallel()
			assertMalformedHistoryDetail(t, test.kind, test.assignment)
		})
	}
}

func assertMalformedHistoryDetail(t *testing.T, kind, assignment string) {
	t.Helper()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	definition := validDomainDefinition(t)
	record, err := repository.CreateAutomation(t.Context(), definition)
	if err != nil {
		t.Fatal(err)
	}
	entity := definition.Triggers[0].Body.(automations.ObservationTrigger).EntityID
	var entryID string
	for range 2 {
		admitted, admitErr := repository.AdmitDeviceFact(
			t.Context(),
			observationFactFor(t, entity, admissionNow),
			devices.EntityStateSnapshot{},
			admissionNow,
			admissionNow.Add(-time.Minute),
			time.UTC,
		)
		if admitErr != nil {
			t.Fatal(admitErr)
		}
		if kind == "run" && len(admitted.StartedRuns) == 1 {
			entryID = string(admitted.StartedRuns[0].ID)
		} else if kind == "skip" && len(admitted.Skips) == 1 {
			entryID = string(admitted.Skips[0].SkipID)
		}
	}
	entry := historyEntry(t, repository, record.ID, entryID)
	assertFullHistoryBeforeCorruption(t, entry, definition.Name)
	want := listHistory(t, repository, record.ID)
	if assignment == "definition_json = '{}'" {
		allowDefinitionRevisionCorruption(t, database)
		mustExec(
			t,
			database,
			"UPDATE automation_definition_revisions SET "+assignment+" WHERE automation_id = ?",
			string(record.ID),
		)
	} else {
		mustExec(t, database, "UPDATE automation_history SET "+assignment+" WHERE id = ?", entryID)
	}
	params := automations.ListHistoryParams{AutomationID: record.ID, Limit: 10}
	for _, continuation := range []bool{false, true} {
		if continuation {
			at, cursor := admissionNow.Add(time.Hour), newRunIDString(t)
			params.BeforeRecordedAt, params.BeforeID = &at, &cursor
		}
		page, listErr := repository.ListHistory(t.Context(), params)
		if listErr != nil || page.HasMore || !reflect.DeepEqual(page.Items, want) {
			t.Fatalf("after=%t summaries changed: %#v, %v; want %#v", continuation, page, listErr, want)
		}
	}
	_, err = repository.GetHistoryEntry(t.Context(), record.ID, entryID)
	if !isStoredCorruption(err) {
		t.Fatalf("malformed detail error = %v", err)
	}
}

func assertFullHistoryBeforeCorruption(t *testing.T, entry automations.HistoryEntry, name string) {
	t.Helper()
	switch entry := entry.(type) {
	case automations.Run:
		if entry.Snapshot.Name != name || len(automations.CommandLeaves(entry.Snapshot.Steps)) != 1 ||
			len(entry.Executions) != 0 || len(entry.MatchedTriggerIDs) != 1 {
			t.Fatalf("retained full Run = %#v", entry)
		}
	case automations.Skip:
		if entry.Reason != automations.SkipBusy || len(entry.MatchedTriggers) != 1 {
			t.Fatalf("retained full Skip = %#v", entry)
		}
	}
}
