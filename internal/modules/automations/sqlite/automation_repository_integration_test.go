//go:build integration

package sqlite_test

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestStoredReadsPreserveCancellation(t *testing.T) {
	t.Parallel()
	repository := newAutomationRepository(t, openAutomationDatabase(t))
	id, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	for name, read := range map[string]func() error{
		"definition": func() error { _, readErr := repository.GetAutomation(ctx, id); return readErr },
		"definitions": func() error {
			_, readErr := repository.ListAutomations(ctx, automations.ListAutomationsParams{})
			return readErr
		},
		"history entry": func() error { _, readErr := repository.GetHistoryEntry(ctx, id, "missing"); return readErr },
		"history summaries": func() error {
			_, readErr := repository.ListHistory(ctx, automations.ListHistoryParams{AutomationID: id})
			return readErr
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if readErr := read(); !errors.Is(readErr, context.Canceled) || isStoredCorruption(readErr) {
				t.Fatalf("canceled read lost operational identity: %v", readErr)
			}
		})
	}
}

// SQLite must persist normalized definitions, increment revisions on replacement,
// and enforce optimistic concurrency for replacement and deletion.
func TestSQLiteRepositoryCreateReplaceDeleteRevisions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)

	definition := validDomainDefinition(t)
	definition.Name = "  Office light  "
	created, err := repository.CreateAutomation(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	if created.Revision != 1 {
		t.Fatalf("created revision = %d, want 1", created.Revision)
	}
	if _, err = automations.ParseAutomationID(string(created.ID)); err != nil {
		t.Fatalf("created ID = %q: %v", created.ID, err)
	}
	if created.Definition.Name != "Office light" {
		t.Fatalf("stored name = %q, want trimmed", created.Definition.Name)
	}
	if created.CreatedAt.IsZero() || !created.CreatedAt.Equal(created.UpdatedAt) {
		t.Fatalf("created timestamps = %v / %v", created.CreatedAt, created.UpdatedAt)
	}
	assertStoredAutomationJSON(t, database, created.ID, "Office light")

	definition.Name = "  Renamed light  "
	replaced, err := repository.ReplaceAutomation(ctx, created.ID, 1, definition)
	if err != nil {
		t.Fatal(err)
	}
	if replaced.Revision != 2 {
		t.Fatalf("replaced revision = %d, want 2", replaced.Revision)
	}
	assertStoredAutomationJSON(t, database, created.ID, "Renamed light")
	if !replaced.CreatedAt.Equal(created.CreatedAt) {
		t.Fatalf("replacement changed created_at: %v -> %v", created.CreatedAt, replaced.CreatedAt)
	}

	if _, err = repository.ReplaceAutomation(ctx, created.ID, 1, definition); !errors.Is(
		err, automations.ErrRevisionConflict,
	) {
		t.Fatalf("stale replacement error = %v, want ErrRevisionConflict", err)
	}
	missingID, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = repository.ReplaceAutomation(ctx, missingID, 1, definition); !errors.Is(
		err, automations.ErrAutomationNotFound,
	) {
		t.Fatalf("unknown replacement error = %v, want ErrAutomationNotFound", err)
	}

	if err = repository.DeleteAutomation(ctx, created.ID, 1); !errors.Is(err, automations.ErrRevisionConflict) {
		t.Fatalf("stale deletion error = %v, want ErrRevisionConflict", err)
	}
	if err = repository.DeleteAutomation(ctx, created.ID, 2); err != nil {
		t.Fatal(err)
	}
	if _, err = repository.GetAutomation(ctx, created.ID); !errors.Is(err, automations.ErrAutomationNotFound) {
		t.Fatalf("read after deletion error = %v, want ErrAutomationNotFound", err)
	}
	if err = repository.DeleteAutomation(ctx, created.ID, 2); !errors.Is(err, automations.ErrAutomationNotFound) {
		t.Fatalf("second deletion error = %v, want ErrAutomationNotFound", err)
	}
}

// Keyset pages must advance without overlap and reproduce the full ID-ordered set.
func TestSQLiteRepositoryListIsKeysetStable(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	var ids []automations.AutomationID
	for index := range 5 {
		definition := validDomainDefinition(t)
		definition.Name = fmt.Sprintf("Automation %d", index)
		created, err := repository.CreateAutomation(ctx, definition)
		if err != nil {
			t.Fatal(err)
		}
		ids = append(ids, created.ID)
	}
	slices.Sort(ids)
	all, err := repository.ListAutomations(ctx, automations.ListAutomationsParams{})
	if err != nil {
		t.Fatal(err)
	}
	if len(all.Items) != 5 || all.HasMore {
		t.Fatalf("unpaged list = %d items, HasMore %v", len(all.Items), all.HasMore)
	}

	var paged []automations.Record
	var after *automations.AutomationID
	for index, size := range []int{2, 2, 1} {
		page, pageErr := repository.ListAutomations(ctx, automations.ListAutomationsParams{
			AfterID: after, Limit: 2,
		})
		if pageErr != nil {
			t.Fatal(pageErr)
		}
		if len(page.Items) != size || page.HasMore != (index < 2) {
			t.Fatalf("page %d = %d items, HasMore %v", index, len(page.Items), page.HasMore)
		}
		paged = append(paged, page.Items...)
		after = &page.Items[size-1].ID
	}
	for index, id := range ids {
		if paged[index].ID != id || all.Items[index].ID != id {
			t.Fatalf("position %d: paged %s, unpaged %s, want %s", index, paged[index].ID, all.Items[index].ID, id)
		}
	}

	if _, err = repository.ListAutomations(
		ctx,
		automations.ListAutomationsParams{Limit: -1},
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("negative limit error = %v, want ErrInvalidAutomation", err)
	}
	if _, err = repository.ListAutomations(
		ctx,
		automations.ListAutomationsParams{Limit: 201},
	); !errors.Is(
		err,
		automations.ErrInvalidAutomation,
	) {
		t.Fatalf("oversized limit error = %v, want ErrInvalidAutomation", err)
	}
}

// ListEnabledAutomations must return only enabled current definitions in
// ascending Automation ID order for the Service admission pre-read.
func TestSQLiteRepositoryListEnabledAutomationsFiltersAndOrders(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	for index, enabled := range []bool{true, false, true} {
		definition := validDomainDefinition(t)
		definition.Name = fmt.Sprintf("Enabled filter %d", index)
		definition.Enabled = enabled
		if _, err := repository.CreateAutomation(ctx, definition); err != nil {
			t.Fatal(err)
		}
	}

	records, err := repository.ListEnabledAutomations(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(records) != 2 {
		t.Fatalf("enabled records = %d, want 2", len(records))
	}
	for index, record := range records {
		if !record.Definition.Enabled {
			t.Fatalf("record %s is disabled", record.ID)
		}
		if index > 0 && records[index-1].ID >= record.ID {
			t.Fatalf("records are not ascending: %s >= %s", records[index-1].ID, record.ID)
		}
	}
}

// Direct writes validate value-only bodies and parameters before persistence.
func TestSQLiteRepositoryRejectsMalformedTypedDefinitions(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	repository := newAutomationRepository(t, openAutomationDatabase(t))
	missingID, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct {
		name   string
		mutate func(definition *automations.Definition)
	}{
		{
			"pointer Trigger body",
			func(definition *automations.Definition) {
				definition.Triggers[0].Body = &automations.EntityEventTrigger{
					EntityID: newEntityID(t), EventName: "single_press",
				}
			},
		},
		{"nil Step body", func(definition *automations.Definition) { definition.Steps[0].Body = nil }},
		{"typed nil Step body", func(definition *automations.Definition) { definition.Steps[0].Body = (*automations.CommandStep)(nil) }},
		{"pointer Command body", func(definition *automations.Definition) {
			command := definition.Steps[0].Body.(automations.CommandStep)
			definition.Steps[0].Body = &command
		}},
		{"pointer Condition body", func(definition *automations.Definition) {
			definition.Conditions = &automations.Condition{ID: "all", Body: &automations.AllCondition{
				Children: []automations.Condition{
					*conditionLeaf("dark", newEntityID(t), automations.ComparisonLessThan, "30"),
					*conditionLeaf("warm", newEntityID(t), automations.ComparisonGreaterThan, "20"),
				},
			}}
		}},
		{
			"parameters are not an object",
			func(definition *automations.Definition) {
				commandBody := definition.Steps[0].Body.(automations.CommandStep)
				commandBody.Parameters = literal(`[]`)
				definition.Steps[0].Body = commandBody
			},
		},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			definition := validDomainDefinition(t)
			test.mutate(&definition)
			if _, createErr := repository.CreateAutomation(ctx, definition); !errors.Is(
				createErr, automations.ErrInvalidAutomation,
			) {
				t.Fatalf("create error = %v, want ErrInvalidAutomation", createErr)
			}
			if _, replaceErr := repository.ReplaceAutomation(
				ctx, missingID, 1, definition,
			); !errors.Is(replaceErr, automations.ErrInvalidAutomation) {
				t.Fatalf("replace error = %v, want ErrInvalidAutomation", replaceErr)
			}
		})
	}
}

// Real SQLite constraints must enforce definition shape, unique active Runs and
// Fact outcomes, Run/Skip exclusivity, and consistent Step evidence.
func TestMigrationEnforcesAutomationStorageInvariants(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)

	automationID := newAutomationIDString(t)
	runID := newRunIDString(t)
	secondRunID := newRunIDString(t)
	skipID := newSkipIDString(t)
	factID := newFactIDString(t)
	factEntityID := string(newEntityID(t))
	factObservationID := newObservationIDString(t)
	insertDefinitionRevision(t, database, automationID, 1, `{}`)

	rejected := []struct {
		name string
		sql  string
		args []any
	}{
		{"definition not an object", `INSERT INTO automation_definition_revisions VALUES (?, 2, ?)`,
			[]any{automationID, `[]`}},
		{"definition not json", `INSERT INTO automation_definition_revisions VALUES (?, 2, ?)`,
			[]any{automationID, `not json`}},
		{"revision below one", `INSERT INTO automation_definition_revisions VALUES (?, 0, ?)`,
			[]any{automationID, `{}`}},
		{"run running with completion", insertHistoryRunSQL,
			[]any{runID, automationID, "running", nil, migrationTimestamp, `[]`}},
		{"run failed without failure code", insertHistoryRunSQL,
			[]any{runID, automationID, "failed", nil, migrationTimestamp, `[]`}},
		{"skip without fact", `INSERT INTO automation_history (
			id, automation_id, automation_name, kind, revision, recorded_at,
			skip_matched_triggers_json, skip_reason, skip_source, condition_decision_json)
			VALUES (?, ?, 'Office light', 'skip', 1, ?, ?, 'stale_fact', 'device_fact',
			'{"mode":"not_configured","bypass_requested":false}')`,
			[]any{skipID, automationID, migrationTimestamp, matchedTriggerJSON(t)}},
		{
			"skip without reason",
			`INSERT INTO automation_history (
			id, automation_id, automation_name, kind, revision, recorded_at,
			fact_id, fact_family, fact_entity_id, fact_variant, fact_causation_id, fact_value_json, fact_emitted_at,
			skip_matched_triggers_json, skip_source, condition_decision_json)
			VALUES (?, ?, 'Office light', 'skip', 1, ?, ?, 'observation', ?, 'applied', ?, 'true', ?,
			?, 'device_fact', '{"mode":"not_configured","bypass_requested":false}')`,
			[]any{
				skipID,
				automationID,
				migrationTimestamp,
				factID,
				factEntityID,
				factObservationID,
				migrationTimestamp,
				matchedTriggerJSON(t),
			},
		},
		{"run carries skip reason", `INSERT INTO automation_history (
			id, automation_id, automation_name, kind, revision, recorded_at,
			definition_revision, run_source, run_status, run_started_at,
			run_matched_trigger_ids_json, skip_reason, condition_decision_json)
			VALUES (?, ?, 'Office light', 'run', 1, ?, 1, 'manual', 'running', ?, '[]', 'stale_fact',
			'{"mode":"not_configured","bypass_requested":false}')`,
			[]any{runID, automationID, migrationTimestamp, migrationTimestamp}},
		{
			"receipt with wrong fact prefix",
			`INSERT INTO automation_fact_receipts (fact_id, automation_id) VALUES (?, ?)`,
			[]any{runID, automationID},
		},
		{
			"receipt with wrong automation prefix",
			`INSERT INTO automation_fact_receipts (fact_id, automation_id) VALUES (?, ?)`,
			[]any{factID, runID},
		},
	}
	for _, test := range rejected {
		if _, err := database.ExecContext(ctx, test.sql, test.args...); err == nil {
			t.Fatalf("%s: invalid row was accepted", test.name)
		}
	}

	// A valid manual running Run, a valid Skip carrying Fact evidence, and one
	// receipt commit. Step executions are sparse and are not preallocated.
	mustExec(t, database, insertHistoryRunSQL, runID, automationID, "running", nil, nil, `[]`)
	mustExec(t, database, `INSERT INTO automation_step_executions
		(run_id, step_id, sequence, kind, phase, started_at, evidence_json)
		VALUES (?, 'wait', 0, 'delay', 'running', ?, '{}')`, runID, migrationTimestamp)
	mustExec(t, database, insertHistorySkipSQL,
		skipID, automationID, migrationTimestamp, factID, factEntityID, factObservationID, `true`, migrationTimestamp,
		matchedTriggerJSON(t), `{"mode":"not_configured","bypass_requested":false}`)
	mustExec(t, database, `INSERT INTO automation_fact_receipts (fact_id, automation_id) VALUES (?, ?)`,
		factID, automationID)

	rejectedAfter := []struct {
		name string
		sql  string
		args []any
	}{
		{"execution without run parent", `INSERT INTO automation_step_executions
			(run_id, step_id, sequence, kind, phase, started_at, evidence_json)
			VALUES (?, 'wait', 0, 'delay', 'running', ?, '{}')`, []any{newRunIDString(t), migrationTimestamp}},
		{
			"verified Command differs from reservation",
			`INSERT INTO automation_step_executions
			(run_id, step_id, sequence, kind, phase, started_at, completed_at, evidence_json)
			VALUES (?, 'finish', 1, 'command', 'succeeded', ?, ?, json_object(
				'command_id', ?, 'correlation_id', ?, 'verified_command_id', ?, 'command_outcome', 'satisfied'))`,
			[]any{
				runID,
				migrationTimestamp,
				migrationTimestamp,
				newCommandIDString(t),
				newCorrelationIDString(t),
				newCommandIDString(t),
			},
		},
		{
			"duplicate Fact outcome with distinct history ID",
			insertHistorySkipSQL,
			[]any{
				newSkipIDString(t),
				automationID,
				migrationTimestamp,
				factID,
				factEntityID,
				factObservationID,
				`true`,
				migrationTimestamp,
				matchedTriggerJSON(t),
				`{"mode":"not_configured","bypass_requested":false}`,
			},
		},
		{"second running run for same automation", insertHistoryRunSQL,
			[]any{secondRunID, automationID, "running", nil, nil, `[]`}},
		{"duplicate fact receipt", `INSERT INTO automation_fact_receipts (fact_id, automation_id) VALUES (?, ?)`,
			[]any{factID, automationID}},
	}
	for _, test := range rejectedAfter {
		if _, err := database.ExecContext(ctx, test.sql, test.args...); err == nil {
			t.Fatalf("%s: invalid row was accepted", test.name)
		}
	}

	var executions int
	if err := database.QueryRowContext(
		ctx, `SELECT count(*) FROM automation_step_executions WHERE run_id = ?`, runID,
	).Scan(&executions); err != nil {
		t.Fatal(err)
	}
	if executions != 1 {
		t.Fatalf("executions = %d, want 1", executions)
	}
}
