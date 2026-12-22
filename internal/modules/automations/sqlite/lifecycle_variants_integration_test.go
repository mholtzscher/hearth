//go:build integration

package sqlite_test

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

//nolint:paralleltest,tparallel // Corruption probes mutate the same retained row sequentially.
func TestCompletedAttemptWithoutReservationAndPartialReservationCorruption(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	ctx := context.Background()
	record, err := repository.CreateAutomation(ctx, validDomainDefinition(t))
	if err != nil {
		t.Fatal(err)
	}
	admission, err := repository.AdmitManualRun(
		ctx,
		automations.ManualRunInput{AutomationID: record.ID},
		devices.EntityStateSnapshot{},
		time.Now().UTC(),
		time.UTC,
	)
	if err != nil {
		t.Fatal(err)
	}
	run, ok := admission.(automations.Run)
	if !ok {
		t.Fatalf("manual admission = %T, want Run", admission)
	}
	initializeStorageRun(t, repository, run)
	if err = recordStorageStep(ctx, repository, run.ID, "light_on", automations.CommandStopped{
		At: run.StartedAt, FailureCode: automations.FailureCoreStopping,
	}); err != nil {
		t.Fatal(err)
	}
	entry, err := repository.GetHistoryEntry(ctx, record.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	retained := entry.(automations.Run)
	completed, ok := retained.Executions[0].Details.(automations.CommandExecutionDetails)
	interrupted, interruptedOK := completed.State.(automations.CommandInterrupted)
	if !ok || !interruptedOK || interrupted.Reservation != nil || completed.StartedAt.IsZero() ||
		!interrupted.CompletedAt.Equal(completed.StartedAt) {
		t.Fatalf("pre-reservation interruption = %#v", retained.Executions[0].Details)
	}
	if interrupted.FailureCode != automations.FailureCoreStopping || interrupted.VerifiedCommandID != nil {
		t.Fatalf("interrupted state = %#v", interrupted)
	}
	terminal, ok := retained.State.(automations.CompletedRun)
	if !ok || automations.RunOutcomeStatus(terminal.Outcome) != automations.RunInterrupted {
		t.Fatalf("Run state = %#v", retained.State)
	}

	var original string
	if err = database.QueryRowContext(ctx,
		`SELECT evidence_json FROM automation_step_executions WHERE run_id = ? AND step_id = 'light_on'`,
		string(run.ID),
	).Scan(&original); err != nil {
		t.Fatal(err)
	}
	for _, test := range []struct{ name, path, id string }{
		{"Command only", "$.command_id", newCommandIDString(t)},
		{"correlation only", "$.correlation_id", newCorrelationIDString(t)},
	} {
		t.Run(test.name, func(t *testing.T) {
			mustExec(t, database, `PRAGMA ignore_check_constraints = ON`)
			mustExec(
				t,
				database,
				`UPDATE automation_step_executions SET evidence_json = json_set(?, ?, ?)
				 WHERE run_id = ? AND step_id = 'light_on'`,
				original, test.path, test.id,
				string(run.ID),
			)
			mustExec(t, database, `PRAGMA ignore_check_constraints = OFF`)
			if _, readErr := repository.GetHistoryEntry(
				ctx,
				record.ID,
				string(run.ID),
			); !isStoredCorruption(readErr) {
				t.Fatalf("partial reservation error = %v, want stored corruption", readErr)
			}
		})
	}
}
