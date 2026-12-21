//go:build integration

package sqlite_test

import (
	"errors"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestRetainedSequenceHistoryUsesImmutableTriggers(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	repo := newAutomationRepository(t, database)
	parent := newAutomationIDString(t)
	id := automations.AutomationID(parent)
	runID, skipID := newRunIDString(t), newSkipIDString(t)
	definition := validDomainDefinition(t)
	stage := automations.HeldStateTrigger{
		EntityID:   newEntityID(t),
		ForSeconds: 1,
		Comparisons: []automations.ObservationComparison{
			{Operator: automations.ComparisonEqual, Operand: []byte("true")},
		},
	}
	definition.Triggers = []automations.Trigger{{ID: "dryer", Body: automations.SequenceTrigger{
		Stages: []automations.HeldStateTrigger{stage, stage}, WithinSeconds: new(int64(10)),
	}}}
	snapshot, err := automations.EncodeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	matched, err := automations.EncodeMatchedTriggers(definition.Triggers)
	if err != nil {
		t.Fatal(err)
	}
	const evidence = `{"trigger_id":"dryer","stages":[
		{"started_at":"2026-09-01T00:00:00Z","due_at":"2026-09-01T00:00:01Z","confirmed_at":"2026-09-01T00:00:02Z"},
		{"started_at":"2026-09-01T00:00:02.000000001Z","due_at":"2026-09-01T00:00:03.000000001Z","confirmed_at":"2026-09-01T00:00:04Z"}
	],"deadline":"2026-09-01T00:00:12Z"}`
	mustExec(t, database, `INSERT INTO automation_definition_revisions (automation_id, revision, definition_json)
		VALUES (?, 1, ?)`, parent, string(snapshot))
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, definition_revision,
		run_source, run_status, run_started_at, run_matched_trigger_ids_json, condition_decision_json, sequence_evidence_json
	) VALUES (?, ?, 'Office light', 'run', 1, '2026-09-01T00:00:04.000000000Z', 1,
		'sequence', 'running', '2026-09-01T00:00:04.000000000Z', '["dryer"]',
		'{"mode":"not_configured","bypass_requested":false}', ?)`, runID, parent, evidence)
	mustExec(t, database, `INSERT INTO automation_history (
		id, automation_id, automation_name, kind, revision, recorded_at, skip_source, skip_reason,
		skip_matched_triggers_json, condition_decision_json, sequence_evidence_json
	) VALUES (?, ?, 'Office light', 'skip', 1, '2026-09-01T00:00:05.000000000Z', 'sequence', 'automation_busy',
		?, '{"mode":"not_configured","bypass_requested":false}', ?)`, skipID, parent, string(matched), evidence)

	start := time.Date(2026, 9, 1, 0, 0, 0, 0, time.UTC)
	want := automations.SequenceCause{Evidence: automations.SequenceEvidence{
		TriggerID: "dryer", Deadline: new(start.Add(12 * time.Second)),
		Stages: []automations.StageEvidence{
			{StartedAt: start, DueAt: start.Add(time.Second), ConfirmedAt: start.Add(2 * time.Second)},
			{
				StartedAt:   start.Add(2*time.Second + time.Nanosecond),
				DueAt:       start.Add(3*time.Second + time.Nanosecond),
				ConfirmedAt: start.Add(4 * time.Second),
			},
		},
	}}
	params := automations.ListHistoryParams{AutomationID: id, Limit: 1}
	for _, entryID := range []string{skipID, runID} {
		page, listErr := repo.ListHistory(t.Context(), params)
		if listErr != nil || len(page.Items) != 1 || page.Items[0].ID != entryID ||
			!reflect.DeepEqual(page.Items[0].Cause, want) {
			t.Fatalf("summary for %s = %#v, %v", entryID, page, listErr)
		}
		params.BeforeID, params.BeforeRecordedAt = &entryID, &page.Items[0].RecordedAt
		entry, readErr := repo.GetHistoryEntry(t.Context(), id, entryID)
		if readErr != nil {
			t.Fatal(readErr)
		}
		var cause automations.AdmissionCause
		switch entry := entry.(type) {
		case automations.Run:
			cause = entry.Cause
		case automations.Skip:
			cause = entry.Cause
		}
		if !reflect.DeepEqual(cause, want) {
			t.Fatalf("detail cause = %#v, want %#v", cause, want)
		}
		// Chronologically valid, but inconsistent with the retained one-second stage.
		mustExec(t, database, `UPDATE automation_history SET sequence_evidence_json =
			json_set(sequence_evidence_json, '$.stages[0].due_at', '2026-09-01T00:00:02Z') WHERE id = ?`, entryID)
		if _, err = repo.GetHistoryEntry(
			t.Context(),
			id,
			entryID,
		); err == nil ||
			errors.Is(err, automations.ErrInvalidAutomation) {
			t.Fatalf("corrupt %s detail error = %v", entryID, err)
		}
	}
	mustExec(t, database, `UPDATE automation_history SET sequence_evidence_json =
		json_set(sequence_evidence_json, '$.deadline', '2026-09-01T00:00:04Z')`)
	params.BeforeID, params.BeforeRecordedAt = nil, nil
	if _, err = repo.ListHistory(t.Context(), params); err == nil || errors.Is(err, automations.ErrInvalidAutomation) {
		t.Fatalf("expired summary error = %v", err)
	}
}
