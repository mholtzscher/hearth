//go:build integration

package sqlite_test

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestEnabledTriggerlessDefinitionHasNoAutomaticAdmission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	database := openAutomationDatabase(t)
	at := scheduleTime(t, "2026-10-02T08:59:00Z")
	repository := scheduleRepo(database, &at)
	definition := validDomainDefinition(t)
	entity := definition.Triggers[0].Body.(automations.ObservationTrigger).EntityID
	definition.Triggers = nil
	definition.Enabled = true
	record, err := repository.CreateAutomation(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	if err = repository.InitializeScheduleWatermark(ctx, at); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	result := scheduleTick(t, repository, at, time.UTC, stateSnapshotWith())
	if result.Outcome.StartedRuns != 0 || len(result.Skips) != 0 {
		t.Fatalf("scheduled = %#v", result)
	}
	fact := observationFactFor(t, entity, at)
	result, err = repository.AdmitDeviceFact(ctx, fact, stateSnapshotWith(), at, at.Add(-time.Hour), time.UTC)
	if err != nil || result.Outcome.StartedRuns != 0 || len(result.Skips) != 0 {
		t.Fatalf("fact = %#v, %v", result, err)
	}
	held, _, err := repository.AdmitDueSequences(
		ctx,
		stateSnapshotWith(),
		at.Add(time.Hour),
		at.Add(time.Hour),
		time.UTC,
		32,
	)
	if err != nil || held.Outcome.StartedRuns != 0 || len(held.Skips) != 0 {
		t.Fatalf("held = %#v, %v", held, err)
	}
	page, err := repository.ListHistory(ctx, automations.ListHistoryParams{AutomationID: record.ID})
	if err != nil || len(page.Items) != 0 {
		t.Fatalf("history = %#v, %v", page, err)
	}
}

// A disabled document with an invalid body must not be decoded by automatic
// admission, but management reads must still report its validation error.
func TestAdmissionFiltersDisabledDefinitionsBeforeDecoding(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	database := openAutomationDatabase(t)
	at := scheduleTime(t, "2026-10-02T08:59:00Z")
	repository := scheduleRepo(database, &at)
	definition := validDomainDefinition(t)
	definition.Triggers = append(definition.Triggers, scheduleDefinition(t, "* * * * *").Triggers...)
	enabled, err := repository.CreateAutomation(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	definition.Enabled = false
	disabled, err := repository.CreateAutomation(ctx, definition)
	if err != nil {
		t.Fatal(err)
	}
	allowDefinitionRevisionCorruption(t, database)
	mustExec(
		t,
		database,
		`UPDATE automation_definition_revisions SET definition_json = json_remove(definition_json, '$.name') WHERE automation_id = ?`,
		string(disabled.ID),
	)
	records, err := repository.ListEnabledAutomations(ctx)
	if err != nil || len(records) != 1 || records[0].ID != enabled.ID {
		t.Fatalf("enabled pre-read = %#v, %v", records, err)
	}
	if err = repository.InitializeScheduleWatermark(ctx, at); err != nil {
		t.Fatal(err)
	}
	at = at.Add(time.Minute)
	scheduled := scheduleTick(t, repository, at, time.UTC, stateSnapshotWith())
	if scheduled.Outcome.StartedRuns != 1 || scheduled.StartedRuns[0].AutomationID != enabled.ID {
		t.Fatalf("schedule admission = %#v", scheduled)
	}
	if err = finishStorageCommandRun(t, repository, scheduled.StartedRuns[0], at); err != nil {
		t.Fatal(err)
	}
	fact := observationFactFor(t, definition.Triggers[0].Body.(automations.ObservationTrigger).EntityID, at)
	admitted, err := repository.AdmitDeviceFact(ctx, fact, stateSnapshotWith(), at, at.Add(-time.Hour), time.UTC)
	if err != nil || admitted.Outcome.StartedRuns != 1 || admitted.StartedRuns[0].AutomationID != enabled.ID {
		t.Fatalf("Fact admission = %#v, %v", admitted, err)
	}
	if _, err = repository.GetAutomation(ctx, disabled.ID); !isStoredCorruption(err) {
		t.Fatalf("disabled management get = %v", err)
	}
	if _, err = repository.ListAutomations(
		ctx,
		automations.ListAutomationsParams{},
	); !isStoredCorruption(err) {
		t.Fatalf("management list = %v", err)
	}
}

func TestEnabledAdmissionReadRejectsInvalidEnablement(t *testing.T) {
	t.Parallel()
	for _, raw := range []string{
		`{}`, `{"name":"only a name"}`, `{"enabled":null}`, `{"enabled":0}`, `{"enabled":"false"}`, `{"enabled":true}`,
	} {
		t.Run(raw, func(t *testing.T) {
			t.Parallel()
			database := openAutomationDatabase(t)
			repository := newAutomationRepository(t, database)
			id := newAutomationIDString(t)
			insertDefinitionRevision(t, database, id, 1, raw)
			mustExec(t, database, `INSERT INTO automations (id, revision, created_at, updated_at)
				VALUES (?, 1, ?, ?)`, id, migrationTimestamp, migrationTimestamp)
			if _, err := repository.ListEnabledAutomations(
				context.Background(),
			); !isStoredCorruption(err) {
				t.Fatalf("invalid enabled document = %v", err)
			}
			if _, err := repository.GetAutomation(t.Context(), automations.AutomationID(id)); !isStoredCorruption(err) {
				t.Fatalf("management get = %v, want stored corruption", err)
			}
		})
	}
}
