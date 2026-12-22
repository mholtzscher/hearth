//go:build integration

package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestGetHistoryEntryKeepsInvalidStoredFactCausePrivate(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	definition := validDomainDefinition(t)
	record, err := repository.CreateAutomation(t.Context(), definition)
	if err != nil {
		t.Fatal(err)
	}
	trigger := definition.Triggers[0].Body.(automations.ObservationTrigger)
	fact := observationFactFor(t, trigger.EntityID, admissionNow)
	result, err := repository.AdmitDeviceFact(
		t.Context(),
		fact,
		stateSnapshotWith(),
		admissionNow,
		admissionNow,
		time.UTC,
	)
	if err != nil || len(result.StartedRuns) != 1 {
		t.Fatalf("admit Fact: outcome=%#v err=%v, want one Run", result.Outcome, err)
	}
	runID := string(result.StartedRuns[0].ID)
	mustExec(t, database, "PRAGMA ignore_check_constraints = ON")
	mustExec(t, database, "UPDATE automation_history SET fact_id = 'private' WHERE id = ?", runID)
	mustExec(t, database, "PRAGMA ignore_check_constraints = OFF")

	_, storedErr := repository.GetHistoryEntry(t.Context(), record.ID, runID)
	var diagnostic interface{ Cause() error }
	if !errors.As(storedErr, &diagnostic) || !errors.Is(diagnostic.Cause(), automations.ErrInvalidDeviceFact) {
		t.Fatalf("stored failure lost private invalid Fact cause: %v", storedErr)
	}
	if errors.Is(storedErr, automations.ErrInvalidDeviceFact) {
		t.Fatalf("stored failure exposed invalid Fact classification: %v", storedErr)
	}
}
