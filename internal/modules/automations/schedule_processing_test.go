package automations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestScheduleServiceDoesNotExecuteOrRetryFailedAdmission(t *testing.T) {
	t.Parallel()
	id, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	runID, err := automations.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	record := automations.Record{ID: id, Revision: 1, Definition: scheduledDefinition(t, "* * * * *", nil)}
	run := automations.NewRunSnapshot(record, runID, automations.ScheduleCause{},
		[]automations.TriggerID{"scheduled"}, automations.NotConfiguredDecision(), runtimeTestNow)
	wantErr := errors.New("commit failed")
	repository := &failedScheduleRepository{run: run, err: wantErr}
	scripted := newScriptedDevices()
	dependencies := runtimeTestDependencies()
	dependencies.HouseholdLocation = time.UTC
	service := automations.NewService(repository, scripted, dependencies)

	_, err = service.ProcessDueSchedules(t.Context())
	waitForRuns(t, service)
	if !errors.Is(err, wantErr) {
		t.Fatalf("failed admission = %v", err)
	}
	if repository.calls != 1 || repository.executorWrites.Load() != 0 || scripted.executionCount() != 0 {
		t.Fatalf("calls = %d, executor persistence attempts = %d, Commands = %d",
			repository.calls, repository.executorWrites.Load(), scripted.executionCount())
	}
}
