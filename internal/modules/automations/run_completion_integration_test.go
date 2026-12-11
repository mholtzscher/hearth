//go:build integration

package automations_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// runCompletionRecorder captures committed Runs the repository reports.
type runCompletionRecorder struct {
	mutex sync.Mutex
	runs  []automations.Run
}

func (recorder *runCompletionRecorder) completed(_ context.Context, run automations.Run) {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	recorder.runs = append(recorder.runs, run)
}

func (recorder *runCompletionRecorder) recorded() []automations.Run {
	recorder.mutex.Lock()
	defer recorder.mutex.Unlock()
	return append([]automations.Run(nil), recorder.runs...)
}

func newCompletionRuntimeService(
	t *testing.T,
	scripted *scriptedDevices,
	dependencies automations.Dependencies,
) (*automations.Service, *automationssqlite.AutomationRepository, *runCompletionRecorder) {
	t.Helper()
	recorder := &runCompletionRecorder{}
	repository := automationssqlite.NewAutomationRepository(
		openAutomationDatabase(t), dependencies, recorder.completed,
	)
	return automations.NewService(repository, scripted, dependencies), repository, recorder
}

func requireReportedRun(t *testing.T, runs []automations.Run, id automations.RunID) automations.Run {
	t.Helper()
	for _, run := range runs {
		if run.ID == id {
			return run
		}
	}
	t.Fatalf("no completion reported for Run %s: %#v", id, runs)
	return automations.Run{}
}

func requireCompletion(
	t *testing.T,
	run automations.Run,
	status automations.RunStatus,
	failureCode string,
) {
	t.Helper()
	completed, ok := run.State.(automations.CompletedRun)
	if !ok {
		t.Fatalf("reported Run state = %#v, want a completed Run", run.State)
	}
	if got := automations.RunOutcomeStatus(completed.Outcome); got != status {
		t.Fatalf("reported status = %s, want %s", got, status)
	}
	code := automations.RunOutcomeFailureCode(completed.Outcome)
	if failureCode == "" {
		if code != nil {
			t.Fatalf("reported failure code = %q, want none", *code)
		}
		return
	}
	if code == nil || *code != failureCode {
		t.Fatalf("reported failure code = %v, want %q", code, failureCode)
	}
	if completed.CompletedAt.Before(run.StartedAt) {
		t.Fatalf("completion %s precedes start %s", completed.CompletedAt, run.StartedAt)
	}
}

// Every successful Run reports exactly one committed record.
func TestRunCompletionReportsSuccessOnce(t *testing.T) {
	t.Parallel()
	dependencies := runtimeTestDependencies()
	service, _, recorder := newCompletionRuntimeService(t, newScriptedDevices(), dependencies)
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	run, err := service.StartManualRun(t.Context(), automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	reported := runs[0]
	if reported.ID != run.ID || reported.AutomationID != record.ID ||
		!reported.StartedAt.Equal(runtimeTestNow) {
		t.Fatalf("reported = %#v, want Run %s of %s started at %s",
			reported, run.ID, record.ID, runtimeTestNow)
	}
	requireCompletion(t, reported, automations.RunSucceeded, "")
	entry := historyEntry(t, service, record.ID, string(run.ID)).(automations.Run)
	requireCompletion(t, entry, automations.RunSucceeded, "")
}

// A failed Command reports its committed failure code once.
func TestRunCompletionReportsCommandFailureOnce(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	failureCode := devices.CommandFailureUpstreamRejected
	scripted.execute = func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
		scripted.recordCommand(terminalCommand(t, input, devices.CommandStatusRejected, &failureCode))
		return devices.CommandResult{}, &devices.CommandExecutionError{
			CommandID: input.ID, Err: devices.ErrUpstreamRejected,
		}
	}
	service, _, recorder := newCompletionRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))
	run, err := service.StartManualRun(t.Context(), automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunFailed, string(failureCode))
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
}

// A failed Function reports its committed reason code once.
func TestRunCompletionReportsFunctionFailureOnce(t *testing.T) {
	t.Parallel()
	stub := &scriptedFunctions{outcome: adapters.Failed{ReasonCode: "provider_refused"}}
	dependencies := runtimeTestDependencies()
	dependencies.Functions = stub
	service, _, recorder := newCompletionRuntimeService(t, newScriptedDevices(), dependencies)
	definition := runtimeDefinition(t, 1)
	definition.Steps = append([]automations.Step{functionNode(t, "inspect")}, definition.Steps...)
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunFailed, "provider_refused")
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
}

// A failed Notification attempt reports its committed reason code once.
func TestRunCompletionReportsNotificationFailureOnce(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	fixture := newNotificationFixture(t, database, func(context.Context, notifications.Attempt) notifications.Evidence {
		return notifications.Evidence{Outcome: notifications.Rejected, ReasonCode: "provider_forbidden"}
	})
	dependencies := runtimeTestDependencies()
	dependencies.Notifications = fixture.service
	recorder := &runCompletionRecorder{}
	repository := automationssqlite.NewAutomationRepository(
		fixture.database, dependencies, recorder.completed,
	)
	service := automations.NewService(repository, newScriptedDevices(), dependencies)
	record := createRuntimeAutomation(t, service, notificationRuntimeDefinition(t, fixture.destination.ID, 0))
	run := admitDelayRun(t, service, record)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunFailed, "provider_forbidden")
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
}

// A value-resolution failure reports the failed selected Step once.
func TestRunCompletionReportsValueFailureOnce(t *testing.T) {
	t.Parallel()
	definition := runtimeDefinition(t, 0)
	definition.Steps = []automations.Step{{ID: "assign", Body: automations.SetVariablesStep{
		Assignments: map[automations.VariableName]automations.ValueBinding{
			"total": {Body: automations.ExpressionValue{Source: "vars.missing.nested"}},
		},
	}}}
	service, _, recorder := newCompletionRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	entry := historyEntry(t, service, record.ID, string(run.ID)).(automations.Run)
	if code := runFailure(entry.State); code == nil {
		t.Fatalf("history Run = %#v, want a failure code", entry)
	}
	requireCompletion(t, runs[0], automations.RunFailed, *runFailure(entry.State))
}

// A failed value initialization reports the committed failure once.
func TestRunCompletionReportsInitializationFailureOnce(t *testing.T) {
	t.Parallel()
	definition := runtimeDefinition(t, 1)
	definition.Variables = map[automations.VariableName]automations.ValueBinding{
		"total": {Body: automations.ExpressionValue{Source: "trigger.missing.nested"}},
	}
	service, _, recorder := newCompletionRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	entry := historyEntry(t, service, record.ID, string(run.ID)).(automations.Run)
	if code := runFailure(entry.State); code == nil {
		t.Fatalf("history Run = %#v, want a failure code", entry)
	}
	requireCompletion(t, runs[0], automations.RunFailed, *runFailure(entry.State))
}

// A branch that cannot read State reports its committed failure once.
func TestRunCompletionReportsBranchFailureOnce(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	scripted.setEntityStateSnapshotError(errors.New("state unavailable"))
	service, _, recorder := newCompletionRuntimeService(t, scripted, runtimeTestDependencies())
	definition := runtimeDefinition(t, 1)
	inner := definition.Steps[0]
	definition.Steps = []automations.Step{
		branchIf("branch", *admissionConditionTree(newEntityID(t), "30"), []automations.Step{inner}, nil),
	}
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunFailed, "branch_state_read_failed")
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
}

// A rejected Sub-Automation fails its parent, and a failed child fails its
// parent: each Run reports once, and the child carries its parent Run.
func TestRunCompletionReportsSubAutomationFailureAndRejection(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, _, recorder := newCompletionRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	a := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	b := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	a.Definition.Steps = []automations.Step{{ID: "to-b", Body: automations.SubAutomationStep{AutomationID: b.ID}}}
	b.Definition.Steps = []automations.Step{{ID: "to-a", Body: automations.SubAutomationStep{AutomationID: a.ID}}}
	if _, err := service.ReplaceAutomation(ctx, a.ID, a.Revision, a.Definition); err != nil {
		t.Fatal(err)
	}
	if _, err := service.ReplaceAutomation(ctx, b.ID, b.Revision, b.Definition); err != nil {
		t.Fatal(err)
	}
	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: a.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	parent := runEntry(historyEntry(t, service, a.ID, string(run.ID)))
	failure := requireExecutionForStep(t, *parent, "to-b").Details.(automations.SubAutomationExecutionDetails)
	childFailed, ok := failure.State.(automations.SubAutomationChildFailed)
	if !ok {
		t.Fatalf("parent Sub-Automation state = %#v", failure.State)
	}
	runs := recorder.recorded()
	if len(runs) != 2 {
		t.Fatalf("reported %d Runs, want the parent and child: %#v", len(runs), runs)
	}
	reportedParent := requireReportedRun(t, runs, run.ID)
	requireCompletion(t, reportedParent, automations.RunFailed, "automation_run_failed")
	reportedChild := requireReportedRun(t, runs, childFailed.ChildRunID)
	requireCompletion(t, reportedChild, automations.RunFailed, "automation_busy")
	cause, ok := reportedChild.Cause.(automations.InvocationCause)
	if !ok || cause.ParentRunID != run.ID || cause.ParentAutomationID != a.ID || cause.ParentStepID != "to-b" {
		t.Fatalf("reported child cause = %#v, want parent Run %s", reportedChild.Cause, run.ID)
	}
}

// An executor fault reports the interrupted Run once.
func TestRunCompletionReportsExecutorFaultOnce(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	scripted.getCommand = func(context.Context, devices.CommandID) (devices.CommandRecord, error) {
		return devices.CommandRecord{}, errors.New("unverifiable command")
	}
	service, _, recorder := newCompletionRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	run, err := service.StartManualRun(t.Context(), automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunInterrupted, automations.FailureExecutorFault)
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
}

// An ambiguous CompleteRun commits success, then its scoped interruption writes
// nothing: the Run reports once, as succeeded, and never as interrupted.
func TestRunCompletionReportsAmbiguousCommitOnlyOnce(t *testing.T) {
	t.Parallel()
	dependencies := runtimeTestDependencies()
	recorder := &runCompletionRecorder{}
	repository := automationssqlite.NewAutomationRepository(
		openAutomationDatabase(t), dependencies, recorder.completed,
	)
	repo := &executorFaultRepository{
		Repository: repository, boundary: "run", commit: true,
		cleanupReached: make(chan struct{}),
	}
	repo.runID.Store(automations.RunID(""))
	scripted := newScriptedDevices()
	service := automations.NewService(repo, scripted, dependencies)
	target := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	repo.target = target.ID
	run, err := service.StartManualRun(t.Context(), automations.ManualRunInput{AutomationID: target.ID})
	awaitExecutorFault(t, repo, err)
	waitForRuns(t, service)

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs after an ambiguous commit, want 1: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunSucceeded, "")
	if runs[0].ID != run.ID {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, run.ID)
	}
	got := runEntry(historyEntry(t, service, target.ID, string(run.ID)))
	if automations.RunStateStatus(got.State) != automations.RunSucceeded {
		t.Fatalf("committed Run = %#v, want succeeded", got)
	}
}

// Startup recovery reports every interrupted Run once and reports nothing for
// a second pass that changes no row.
func TestRunCompletionReportsStartupInterruptOnce(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	dependencies := runtimeTestDependencies()
	service, repository, recorder := newCompletionRuntimeService(t, newScriptedDevices(), dependencies)
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	if _, err := repository.AdmitManualRun(
		ctx,
		automations.ManualRunInput{AutomationID: record.ID},
		devices.EntityStateSnapshot{},
		runtimeTestNow,
	); err != nil {
		t.Fatal(err)
	}
	history := listHistory(t, service, record.ID)
	if len(history) != 1 {
		t.Fatalf("history = %#v, want one running Run", history)
	}
	if err := service.InterruptActiveRuns(ctx, runtimeTestNow.Add(time.Minute)); err != nil {
		t.Fatal(err)
	}
	if err := service.InterruptActiveRuns(ctx, runtimeTestNow.Add(2*time.Minute)); err != nil {
		t.Fatal(err)
	}

	runs := recorder.recorded()
	if len(runs) != 1 {
		t.Fatalf("reported %d Runs, want one startup interruption: %#v", len(runs), runs)
	}
	requireCompletion(t, runs[0], automations.RunInterrupted, automations.FailureCoreRestarted)
	if runs[0].ID != automations.RunID(history[0].ID) {
		t.Fatalf("reported Run = %s, want %s", runs[0].ID, history[0].ID)
	}
}
