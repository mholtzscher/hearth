//go:build integration

package automations_test

import (
	"context"
	"errors"
	"slices"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type subAutomationAdmissionObserver struct {
	automations.Repository

	rejected chan struct{}
}

type changingSubAutomationAdmission struct {
	automations.Repository

	change   func(context.Context) error
	attempts atomic.Int32
	result   chan error
}

func (repo *changingSubAutomationAdmission) AdmitSubAutomationRun(
	ctx context.Context,
	input automations.SubAutomationStepInput,
	snapshot devices.EntityStateSnapshot,
	at time.Time,
	location *time.Location,
) (*automations.Run, error) {
	first := repo.attempts.Add(1) == 1
	var run *automations.Run
	err := repo.change(ctx)
	if err == nil {
		run, err = repo.Repository.AdmitSubAutomationRun(ctx, input, snapshot, at, location)
	}
	if first {
		repo.result <- err
	}
	return run, err
}

func (repo *subAutomationAdmissionObserver) AdmitSubAutomationRun(
	ctx context.Context,
	input automations.SubAutomationStepInput,
	snapshot devices.EntityStateSnapshot,
	at time.Time,
	location *time.Location,
) (*automations.Run, error) {
	run, err := repo.Repository.AdmitSubAutomationRun(ctx, input, snapshot, at, location)
	if err == nil && run == nil {
		close(repo.rejected)
	}
	return run, err
}

func TestSubAutomationExecutesChildAndRecordsReciprocalHistory(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, database := newRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	childDefinition := runtimeDefinition(t, 1)
	childDefinition.Triggers = nil
	childDefinition.Enabled = false
	child := createRuntimeAutomation(t, service, childDefinition)
	parentDefinition := runtimeDefinition(t, 1)
	parentDefinition.Steps = append(
		[]automations.Step{{ID: "sub_automation", Body: automations.SubAutomationStep{AutomationID: child.ID}}},
		parentDefinition.Steps...)
	parent := createRuntimeAutomation(t, service, parentDefinition)
	started, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(started.ID))
	if err != nil {
		t.Fatal(err)
	}
	run := entry.(automations.Run)
	if automations.RunStateStatus(run.State) != automations.RunSucceeded || len(run.Executions) != 2 {
		t.Fatalf("parent = %#v", run)
	}
	details, ok := run.Executions[0].Details.(automations.SubAutomationExecutionDetails)
	if !ok {
		t.Fatalf("SubAutomation evidence = %#v", run.Executions[0])
	}
	succeeded, ok := details.State.(automations.SubAutomationSucceeded)
	if !ok {
		t.Fatalf("SubAutomation state = %#v", details.State)
	}
	childEntry, err := service.GetHistoryEntry(ctx, child.ID, string(succeeded.ChildRunID))
	if err != nil {
		t.Fatal(err)
	}
	childRun := childEntry.(automations.Run)
	cause, ok := childRun.Cause.(automations.InvocationCause)
	if !ok || cause.ParentAutomationID != parent.ID || cause.ParentRunID != started.ID ||
		cause.ParentStepID != "sub_automation" ||
		len(childRun.MatchedTriggerIDs) != 0 ||
		automations.RunStateStatus(childRun.State) != automations.RunSucceeded {
		t.Fatalf("child = %#v", childRun)
	}
	if _, err = database.ExecContext(
		ctx,
		`DELETE FROM automation_history WHERE id = ?`,
		string(childRun.ID),
	); err != nil {
		t.Fatal(err)
	}
	entry, err = service.GetHistoryEntry(ctx, parent.ID, string(started.ID))
	if err != nil || automations.RunStateStatus(entry.(automations.Run).State) != automations.RunSucceeded {
		t.Fatalf("parent after child expiry = %#v, %v", entry, err)
	}
}

func TestSubAutomationDefinitionChangeAfterSnapshotStopsWithoutRetry(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scripted := newScriptedDevices()
	base := newAutomationRepository(t, openAutomationDatabase(t))
	repo := &changingSubAutomationAdmission{Repository: base, result: make(chan error, 1)}
	service := automations.NewService(repo, scripted, runtimeTestDependencies())
	first, added := newEntityID(t), newEntityID(t)
	childDefinition := runtimeDefinition(t, 1)
	childDefinition.Conditions = admissionConditionTree(first, "30")
	child := createRuntimeAutomation(t, service, childDefinition)
	parentDefinition := runtimeDefinition(t, 1)
	parentDefinition.Steps = append(
		[]automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}},
		parentDefinition.Steps...,
	)
	parent := createRuntimeAutomation(t, service, parentDefinition)
	oldCondition := *childDefinition.Conditions
	addedCondition := *admissionConditionTree(added, "30")
	addedCondition.ID = "added"
	childDefinition.Conditions = &automations.Condition{
		ID: "both", Body: automations.AllCondition{Children: []automations.Condition{oldCondition, addedCondition}},
	}
	repo.change = func(ctx context.Context) error {
		_, err := base.ReplaceAutomation(ctx, child.ID, child.Revision, childDefinition)
		return err
	}
	scripted.setEntityStateSnapshot(admissionSnapshot(admissionState(t, first, `{"level":10}`, runtimeTestNow)))
	started, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	var admissionErr error
	select {
	case admissionErr = <-repo.result:
	case <-time.After(5 * time.Second):
		t.Fatal("child admission did not return")
	}
	if !errors.Is(admissionErr, automations.ErrConditionSnapshotRequired) {
		t.Fatalf("child admission error = %v, want snapshot coverage error", admissionErr)
	}
	waitForRuns(t, service)
	if got := repo.attempts.Load(); got != 1 {
		t.Fatalf("child admission attempts = %d, want one", got)
	}
	requests := scripted.snapshotRequests()
	if len(requests) != 1 || !slices.Equal(requests[0], []devices.EntityID{first}) {
		t.Fatalf("State pre-reads = %v, want only original Condition Entity", requests)
	}
	if history := listHistory(t, service, child.ID); len(history) != 0 {
		t.Fatalf("child history = %#v, want no Run or Skip", history)
	}
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(started.ID))
	if err != nil {
		t.Fatal(err)
	}
	run := entry.(automations.Run)
	completed, ok := run.State.(automations.CompletedRun)
	if !ok || automations.RunOutcomeStatus(completed.Outcome) != automations.RunInterrupted ||
		automations.RunOutcomeFailureCode(completed.Outcome) == nil ||
		*automations.RunOutcomeFailureCode(completed.Outcome) != automations.FailureExecutorFault || len(run.Executions) != 0 {
		t.Fatalf("parent = %#v, want executor fault before SubAutomation reach", run)
	}
	if count := scripted.executionCount(); count != 0 {
		t.Fatalf("Commands executed = %d, want no child or downstream effect", count)
	}
}

func gateChildCommand(t *testing.T, service *automations.Service, scripted *scriptedDevices) (<-chan struct{}, func()) {
	t.Helper()
	gate, started := make(chan struct{}), make(chan struct{})
	scripted.block = gate
	signal := sync.OnceFunc(func() { close(started) })
	scripted.onStart = func(devices.CommandInput) { signal() }
	release := sync.OnceFunc(func() { close(gate) })
	t.Cleanup(func() {
		release()
		waitForRuns(t, service)
	})
	return started, release
}

func awaitSubAutomation(t *testing.T, signal <-chan struct{}, event string) {
	t.Helper()
	select {
	case <-signal:
	case <-time.After(5 * time.Second):
		t.Fatalf("timed out waiting for %s", event)
	}
}

func requireCommandEntities(t *testing.T, scripted *scriptedDevices, want ...devices.EntityID) {
	t.Helper()
	scripted.mu.Lock()
	defer scripted.mu.Unlock()
	var got []devices.EntityID
	for _, command := range scripted.executions {
		got = append(got, command.EntityID)
	}
	if !slices.Equal(got, want) {
		t.Fatalf("Command entities = %v, want %v", got, want)
	}
}

func TestSubAutomationWaitsAndShutdownJoinsChild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scripted := newScriptedDevices()
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	started, release := gateChildCommand(t, service, scripted)
	child := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	definition := runtimeDefinition(t, 1)
	definition.Steps = append(
		[]automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}},
		definition.Steps...)
	parent := createRuntimeAutomation(t, service, definition)
	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	awaitSubAutomation(t, started, "child Command")
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	active := entry.(automations.Run)
	if automations.RunStateStatus(active.State) != automations.RunRunning || len(active.Executions) != 1 {
		t.Fatalf("parent while child blocked = %#v", active)
	}
	running, ok := active.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationRunning)
	if !ok {
		t.Fatalf("parent evidence = %#v", active.Executions)
	}
	service.StopAdmission()
	short, cancel := context.WithCancel(ctx)
	cancel()
	if err = service.Drain(short); err == nil {
		t.Fatal("Drain returned before blocked child finished")
	}
	release()
	deadline, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err = service.Drain(deadline); err != nil {
		t.Fatal(err)
	}
	entry, err = service.GetHistoryEntry(ctx, parent.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	parentRun := entry.(automations.Run)
	if automations.RunStateStatus(parentRun.State) != automations.RunInterrupted || len(parentRun.Executions) != 1 {
		t.Fatalf("stopped parent = %#v", parentRun)
	}
	stopped, ok := parentRun.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationInterrupted)
	if !ok || stopped.ChildRunID != running.ChildRunID || stopped.ReasonCode != automations.FailureCoreStopping ||
		runFailure(parentRun.State) == nil || *runFailure(parentRun.State) != automations.FailureCoreStopping {
		t.Fatalf("stopped parent = %#v", parentRun)
	}
	childRun := runEntry(historyEntry(t, service, child.ID, string(running.ChildRunID)))
	if childRun == nil || automations.RunStateStatus(childRun.State) != automations.RunInterrupted ||
		runFailure(childRun.State) == nil || *runFailure(childRun.State) != automations.FailureCoreStopping {
		t.Fatalf("child after Drain = %#v", childRun)
	}
	requireCommandEntities(t, scripted, child.Definition.Steps[0].Body.(automations.CommandStep).EntityID)
}

func TestSubAutomationWaitsForChildBeforeParentCommand(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scripted := newScriptedDevices()
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	started, release := gateChildCommand(t, service, scripted)
	child := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	definition := runtimeDefinition(t, 1)
	definition.Steps = append(
		[]automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}},
		definition.Steps...)
	parent := createRuntimeAutomation(t, service, definition)
	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	awaitSubAutomation(t, started, "child Command")
	childEntity := child.Definition.Steps[0].Body.(automations.CommandStep).EntityID
	parentEntity := parent.Definition.Steps[1].Body.(automations.CommandStep).EntityID
	requireCommandEntities(t, scripted, childEntity)
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	if len(entry.(automations.Run).Executions) != 1 {
		t.Fatalf("parent ran ahead: %#v", entry)
	}
	release()
	waitForRuns(t, service)
	requireCommandEntities(t, scripted, childEntity, parentEntity)
	entry, err = service.GetHistoryEntry(ctx, parent.ID, string(run.ID))
	if err != nil || automations.RunStateStatus(entry.(automations.Run).State) != automations.RunSucceeded {
		t.Fatalf("completed parent = %#v, %v", entry, err)
	}
}

func TestSubAutomationCycleFailsViaBusyAdmission(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, _ := newRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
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
	entry, err := service.GetHistoryEntry(ctx, a.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	parent := entry.(automations.Run)
	failure, ok := parent.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationChildFailed)
	if !ok || automations.RunStateStatus(parent.State) != automations.RunFailed {
		t.Fatalf("parent = %#v", parent)
	}
	entry, err = service.GetHistoryEntry(ctx, b.ID, string(failure.ChildRunID))
	if err != nil {
		t.Fatal(err)
	}
	nested := entry.(automations.Run)
	rejected, ok := nested.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationRejected)
	if !ok || rejected.ReasonCode != "automation_busy" || rejected.SkipID != nil {
		t.Fatalf("nested = %#v", nested)
	}
}

func TestSequentialInvocationsCreateDistinctChildRuns(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	service, _ := newRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	child := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	definition := runtimeDefinition(t, 1)
	definition.Steps = []automations.Step{
		{ID: "first", Body: automations.SubAutomationStep{AutomationID: child.ID}},
		{ID: "second", Body: automations.SubAutomationStep{AutomationID: child.ID}},
	}
	parent := createRuntimeAutomation(t, service, definition)
	started, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(started.ID))
	if err != nil {
		t.Fatal(err)
	}
	run := entry.(automations.Run)
	if automations.RunStateStatus(run.State) != automations.RunSucceeded || len(run.Executions) != 2 {
		t.Fatalf("parent = %#v", run)
	}
	first := run.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationSucceeded)
	second := run.Executions[1].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationSucceeded)
	if first.ChildRunID == second.ChildRunID || len(listHistory(t, service, child.ID)) != 2 {
		t.Fatalf("children = %#v, %#v", first, second)
	}
}

func TestConcurrentCallersRejectBusyChild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scripted := newScriptedDevices()
	deps := runtimeTestDependencies()
	database := openAutomationDatabase(t)
	repo := &subAutomationAdmissionObserver{
		Repository: automationssqlite.NewAutomationRepository(database, deps, automations.DiscardRunCompleted),
		rejected:   make(chan struct{}),
	}
	service := automations.NewService(repo, scripted, deps)
	started, release := gateChildCommand(t, service, scripted)
	child := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	definition := runtimeDefinition(t, 1)
	definition.Steps = []automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}}
	first := createRuntimeAutomation(t, service, definition)
	second := createRuntimeAutomation(t, service, definition)
	firstRun, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: first.ID})
	if err != nil {
		t.Fatal(err)
	}
	awaitSubAutomation(t, started, "child Command")
	secondRun, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: second.ID})
	if err != nil {
		t.Fatal(err)
	}
	awaitSubAutomation(t, repo.rejected, "busy child rejection")
	release()
	waitForRuns(t, service)
	retained := runEntry(historyEntry(t, service, second.ID, string(secondRun.ID)))
	if retained == nil || automations.RunStateStatus(retained.State) != automations.RunFailed ||
		len(retained.Executions) != 1 {
		t.Fatalf("second caller = %#v", retained)
	}
	rejected, ok := retained.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationRejected)
	if !ok || rejected.ReasonCode != "automation_busy" || rejected.SkipID != nil {
		t.Fatalf("second caller = %#v", retained)
	}
	winner := runEntry(historyEntry(t, service, first.ID, string(firstRun.ID)))
	if winner == nil || automations.RunStateStatus(winner.State) != automations.RunSucceeded ||
		len(winner.Executions) != 1 {
		t.Fatalf("first caller = %#v", winner)
	}
	success, ok := winner.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationSucceeded)
	children := listHistory(t, service, child.ID)
	if !ok || len(children) != 1 || children[0].ID != string(success.ChildRunID) ||
		children[0].Body != (automations.RunHistorySummary{Status: automations.RunSucceeded}) {
		t.Fatalf("first caller = %#v, child history = %#v", winner, children)
	}
}

type subCompletionObserver struct {
	automations.Repository

	attempts int
	err      error
}

func (repo *subCompletionObserver) CompleteSubAutomationStep(
	ctx context.Context, input automations.SubAutomationStepInput, at time.Time,
) (automations.SubAutomationExecutionDetails, error) {
	repo.attempts++
	details, err := repo.Repository.CompleteSubAutomationStep(ctx, input, at)
	repo.err = err
	return details, err
}

func TestSubAutomationCompletionFaultStopsParentWithoutReplayingChild(t *testing.T) {
	t.Parallel()
	ctx := t.Context()
	scripted := newScriptedDevices()
	database := openAutomationDatabase(t)
	repo := &subCompletionObserver{Repository: newAutomationRepository(t, database)}
	service := automations.NewService(repo, scripted, runtimeTestDependencies())
	child := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
	definition := runtimeDefinition(t, 1)
	definition.Steps = append(
		[]automations.Step{{ID: "call", Body: automations.SubAutomationStep{AutomationID: child.ID}}},
		definition.Steps...)
	parent := createRuntimeAutomation(t, service, definition)
	if _, err := database.ExecContext(
		ctx,
		`CREATE TRIGGER fail_sub_automation_completion BEFORE UPDATE ON automation_step_executions WHEN NEW.kind='sub_automation' AND NEW.phase='succeeded' BEGIN SELECT RAISE(ABORT,'injected'); END`,
	); err != nil {
		t.Fatal(err)
	}
	run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: parent.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	if repo.attempts != 1 || repo.err == nil || !strings.Contains(repo.err.Error(), "injected") {
		t.Fatalf("completion attempts = %d, error = %v", repo.attempts, repo.err)
	}
	entry, err := service.GetHistoryEntry(ctx, parent.ID, string(run.ID))
	if err != nil {
		t.Fatal(err)
	}
	retained := entry.(automations.Run)
	if automations.RunStateStatus(retained.State) != automations.RunInterrupted || len(retained.Executions) != 1 {
		t.Fatalf("parent = %#v", retained)
	}
	interrupted, ok := retained.Executions[0].Details.(automations.SubAutomationExecutionDetails).State.(automations.SubAutomationInterrupted)
	if !ok || interrupted.ReasonCode != automations.FailureExecutorFault {
		t.Fatalf("SubAutomation = %#v", retained.Executions[0])
	}
	requireCommandEntities(t, scripted, child.Definition.Steps[0].Body.(automations.CommandStep).EntityID)
	children := listHistory(t, service, child.ID)
	if len(children) != 1 || children[0].ID != string(interrupted.ChildRunID) ||
		children[0].Body != (automations.RunHistorySummary{Status: automations.RunSucceeded}) {
		t.Fatalf("child history = %#v, parent link = %#v", children, interrupted)
	}
	childRun := runEntry(historyEntry(t, service, child.ID, string(interrupted.ChildRunID)))
	if childRun == nil || len(childRun.Executions) != 1 {
		t.Fatalf("child Run = %#v", childRun)
	}
	command, ok := childRun.Executions[0].Details.(automations.CommandExecutionDetails).State.(automations.CommandSucceeded)
	scripted.mu.Lock()
	defer scripted.mu.Unlock()
	if !ok || command.Reservation.CommandID != scripted.executions[0].ID {
		t.Fatalf("child Command = %#v, dispatched = %#v", command, scripted.executions)
	}
}
