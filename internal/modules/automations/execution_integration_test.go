//go:build integration

package automations_test

import (
	"context"
	"errors"
	"sync"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// The next Step must wait for the prior Command's successful terminal outcome.
func TestRunExecutesStepsSequentially(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	gate := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	scripted.block = gate
	scripted.onStart = func(devices.CommandInput) { once.Do(func() { close(started) }) }
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))

	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	<-started
	if scripted.executionCount() != 1 {
		t.Fatalf("executions before Step 1 completed = %d, want 1", scripted.executionCount())
	}
	midway := historyEntry(t, service, record.ID, string(run.ID))
	if runEntry(midway) == nil {
		t.Fatalf("midway entry is not a Run: %#v", midway)
	}
	leaves := automations.CommandLeaves(runEntry(midway).Snapshot.Steps)
	first := requireExecutionForStep(t, *runEntry(midway), leaves[0].ID).Details.(automations.CommandExecutionDetails)
	if running, ok := first.State.(automations.CommandRunning); !ok ||
		running.Reservation.CommandID == "" || running.Reservation.CorrelationID == "" {
		t.Fatalf("first command execution = %#v, want running reservation", first)
	}
	if _, reached := executionForStep(*runEntry(midway), leaves[1].ID); reached {
		t.Fatalf("second command reached before first completed: %#v", runEntry(midway).Executions)
	}
	close(gate)
	waitForRuns(t, service)

	finished := historyEntry(t, service, record.ID, string(run.ID))
	if runEntry(finished) == nil || automations.RunStateStatus(runEntry(finished).State) != automations.RunSucceeded {
		t.Fatalf("finished Run = %#v", runEntry(finished))
	}
	if scripted.executionCount() != 2 {
		t.Fatalf("executions after success = %d, want 2", scripted.executionCount())
	}
	for _, leaf := range automations.CommandLeaves(runEntry(finished).Snapshot.Steps) {
		command := requireExecutionForStep(t, *runEntry(finished), leaf.ID).Details.(automations.CommandExecutionDetails)
		succeeded, ok := command.State.(automations.CommandSucceeded)
		if !ok || succeeded.CompletedAt.IsZero() || succeeded.Reservation.CommandID == "" || succeeded.Outcome == nil {
			t.Fatalf("command execution %q = %#v, want verified success", leaf.ID, command)
		}
		outcome, satisfied := succeeded.Outcome.(automations.SatisfiedCommand)
		if !satisfied || outcome.VerifiedCommandID != succeeded.Reservation.CommandID {
			t.Fatalf("command execution %q has unexpected success evidence: %#v", leaf.ID, succeeded.Outcome)
		}
	}
}

// The first failure stops the Run without retries; later Steps remain absent from Executions.
func TestRunStopsAtFirstFailureWithoutRetry(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	failureCode := devices.CommandFailureUpstreamRejected
	scripted.execute = func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
		scripted.recordCommand(terminalCommand(t, input, devices.CommandStatusRejected, &failureCode))
		return devices.CommandResult{}, &devices.CommandExecutionError{
			CommandID: input.ID, Err: devices.ErrUpstreamRejected,
		}
	}
	service, _, recorder := newCompletionRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 3))

	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	recorder.requireFailure(t, run.ID, string(failureCode))

	if scripted.executionCount() != 1 {
		t.Fatalf("executions = %d, want exactly 1 (no retry, no later Step)", scripted.executionCount())
	}
	entry := historyEntry(t, service, record.ID, string(run.ID))
	if runEntry(entry) == nil || automations.RunStateStatus(runEntry(entry).State) != automations.RunFailed {
		t.Fatalf("Run = %#v, want failed", runEntry(entry))
	}
	if runFailure(runEntry(entry).State) == nil || *runFailure(runEntry(entry).State) != string(failureCode) {
		t.Fatalf("Run failure code = %v, want %q", runFailure(runEntry(entry).State), failureCode)
	}
	leaves := automations.CommandLeaves(runEntry(entry).Snapshot.Steps)
	first := requireExecutionForStep(t, *runEntry(entry), leaves[0].ID).Details.(automations.CommandExecutionDetails)
	failed, ok := first.State.(automations.CommandFailed)
	if !ok || failed.FailureCode != string(failureCode) || failed.CompletedAt.IsZero() {
		t.Fatalf("first command = %#v, want failed", first)
	}
	for _, leaf := range leaves[1:] {
		if execution, reached := executionForStep(*runEntry(entry), leaf.ID); reached {
			t.Fatalf("later command was reached: %#v", execution)
		}
	}
}

// A mismatched Command must stop only its Run with executor_fault without
// exposing an unverified link.
func TestRunLinksCommandOnlyAfterOwnershipVerification(t *testing.T) {
	t.Parallel()
	otherCorrelation, err := devices.NewCorrelationID()
	if err != nil {
		t.Fatal(err)
	}
	otherID, err := devices.NewCommandID()
	if err != nil {
		t.Fatal(err)
	}
	otherEntity := newEntityID(t)
	for _, test := range []struct {
		name   string
		change func(*devices.CommandRecord)
	}{
		{"correlation", func(r *devices.CommandRecord) { r.CorrelationID = otherCorrelation }},
		{"identity", func(r *devices.CommandRecord) { r.ID = otherID }},
		{"entity", func(r *devices.CommandRecord) { r.EntityID = otherEntity }},
		{"operation", func(r *devices.CommandRecord) { r.OperationName = "toggle" }},
		{"parameters", func(r *devices.CommandRecord) { r.Parameters = devices.CommandParameters(`{"value":false}`) }},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			var durable devices.CommandRecord
			scripted.execute = func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
				durable = terminalCommand(t, input, devices.CommandStatusSatisfied, nil)
				test.change(&durable)
				return devices.CommandResult{CommandID: input.ID, Outcome: devices.OutcomeDispatched}, nil
			}
			scripted.getCommand = func(context.Context, devices.CommandID) (devices.CommandRecord, error) {
				return durable, nil
			}
			service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
			record := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))
			run := admitDelayRun(t, service, record)
			waitForRuns(t, service)
			requireUnverifiedCommandFault(t, service, scripted, run)
			if _, admissionErr := service.StartManualRun(
				t.Context(),
				automations.ManualRunInput{AutomationID: record.ID},
			); admissionErr != nil {
				t.Fatalf("independent post-fault Run admission = %v", admissionErr)
			}
			waitForRuns(t, service)
		})
	}
}

// Neither a successful dispatch nor a creation error substitutes for durable terminal evidence.
func TestRunTreatsMissingOrNonterminalCommandAsFault(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name    string
		status  devices.CommandStatus
		success bool
	}{
		{"missing after creation error", "", false},
		{"missing after dispatch", "", true},
		{"missing completion time", devices.CommandStatusSatisfied, false},
		{"requested with timestamp", devices.CommandStatusRequested, false},
		{"accepted with timestamp", devices.CommandStatusAccepted, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			scripted.execute = func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
				if test.success {
					return devices.CommandResult{CommandID: input.ID, Outcome: devices.OutcomeDispatched}, nil
				}
				if test.status != "" {
					record := terminalCommand(t, input, test.status, nil)
					if test.status == devices.CommandStatusSatisfied {
						record.CompletedAt = nil
					}
					scripted.recordCommand(record)
				}
				return devices.CommandResult{}, &devices.CommandExecutionError{
					CommandID: input.ID, Err: errors.New("dispatch failed"),
				}
			}
			service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
			record := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))
			run := admitDelayRun(t, service, record)
			waitForRuns(t, service)
			requireUnverifiedCommandFault(t, service, scripted, run)
		})
	}
}

func requireUnverifiedCommandFault(
	t *testing.T,
	service *automations.Service,
	scripted *scriptedDevices,
	run automations.Run,
) {
	t.Helper()
	got := historyEntry(t, service, run.AutomationID, string(run.ID)).(automations.Run)
	requireCompletion(t, got, automations.RunInterrupted, automations.FailureExecutorFault)
	if len(got.Executions) != 1 || scripted.executionCount() != 1 || !service.AdmissionOpen() {
		t.Fatalf(
			"executions=%#v dispatches=%d admission=%t",
			got.Executions,
			scripted.executionCount(),
			service.AdmissionOpen(),
		)
	}
	first := requireExecutionForStep(t, got, run.Snapshot.Steps[0].ID).Details.(automations.CommandExecutionDetails)
	interrupted, ok := first.State.(automations.CommandInterrupted)
	input := scripted.executions[0]
	if !ok || interrupted.VerifiedCommandID != nil || interrupted.FailureCode != automations.FailureExecutorFault ||
		interrupted.Reservation == nil || interrupted.Reservation.CommandID != input.ID ||
		interrupted.Reservation.CorrelationID != input.CorrelationID {
		t.Fatalf("command = %#v, want interrupted with original reservation and no verified link", first)
	}
}

// Confirmed pre-creation rejection fails the Step without an executor fault or Command link.
func TestRunClassifiesPreCreationFailureWithoutFault(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	scripted.execute = func(context.Context, devices.CommandInput) (devices.CommandResult, error) {
		return devices.CommandResult{}, devices.ErrInvalidCommand
	}
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))

	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	entry := historyEntry(t, service, record.ID, string(run.ID))
	if runEntry(entry) == nil || automations.RunStateStatus(runEntry(entry).State) != automations.RunFailed {
		t.Fatalf("Run = %#v, want failed", runEntry(entry))
	}
	leaf := automations.CommandLeaves(runEntry(entry).Snapshot.Steps)[0]
	command := requireExecutionForStep(t, *runEntry(entry), leaf.ID).Details.(automations.CommandExecutionDetails)
	failed, ok := command.State.(automations.CommandFailed)
	if !ok || failed.FailureCode != automations.FailureInvalidCommand || failed.CompletedAt.IsZero() ||
		failed.VerifiedCommandID != nil || len(runEntry(entry).Executions) != 1 || scripted.executionCount() != 1 ||
		failed.Reservation.CommandID != scripted.executions[0].ID ||
		failed.Reservation.CorrelationID != scripted.executions[0].CorrelationID {
		t.Fatalf("command execution = %#v, want invalid_command failure", command)
	}
	if !service.AdmissionOpen() {
		t.Fatal("pre-creation failure latched a fault")
	}
}
