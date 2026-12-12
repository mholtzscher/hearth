//go:build integration

package automations_test

import (
	"context"
	"errors"
	"reflect"
	"sync/atomic"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func recordDelayStart(
	ctx context.Context,
	repository automations.Repository,
	record automations.StepExecutionRecord,
) error {
	return repository.RecordStep(ctx, record)
}

func completeDelay(
	ctx context.Context,
	repository automations.Repository,
	completion automations.StepExecutionCompletion,
) error {
	return repository.CompleteStep(ctx, completion)
}

func delayService(
	t *testing.T,
	scripted *scriptedDevices,
	dependencies automations.Dependencies,
) (*automations.Service, *delayWriteRepository) {
	t.Helper()
	database := openAutomationDatabase(t)
	repository := &delayWriteRepository{
		Repository: automationssqlite.NewAutomationRepository(database, dependencies, automations.DiscardRunCompleted),
	}
	service := automations.NewService(repository, scripted, dependencies)
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		if err := service.Drain(ctx); err != nil {
			t.Error(err)
		}
	})
	return service, repository
}

// A2: a delay-only Run succeeds without Command identities or device execution.
func TestDelayOnlyRun(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	service, _ := delayService(t, scripted, runtimeTestDependencies())
	definition := runtimeDefinition(t, 0)
	definition.Steps = []automations.Step{delayStep("wait", 10)}
	run := startBranchRun(t, service, definition)
	if automations.RunStateStatus(run.State) != automations.RunSucceeded ||
		scripted.executionCount() != 0 || len(run.Executions) != 1 ||
		run.Executions[0].StepID != "wait" || run.Executions[0].Sequence != 0 {
		t.Fatalf("delay-only result = %#v", run)
	}
	delay := run.Executions[0].Details.(automations.DelayExecutionDetails)
	delayState, succeeded := delay.State.(automations.DelaySucceeded)
	if !succeeded || delayState.CompletedAt.Before(delay.StartedAt) {
		t.Fatalf("delay execution = %#v", delay)
	}
}

// A4: waits follow successful Commands and retain independent reached positions.
//
//nolint:gocognit // The routing/failure matrix checks independent evidence and device ordering together.
func TestDelaySelectedTraversalAndPriorFailure(t *testing.T) {
	t.Parallel()
	for _, failed := range []bool{false, true} {
		t.Run(
			map[bool]string{false: "selected nested waits", true: "prior Command failed"}[failed],
			func(t *testing.T) {
				t.Parallel()
				scripted := newScriptedDevices()
				service, repository := delayService(t, scripted, runtimeTestDependencies())
				definition := runtimeDefinition(t, 3)
				commands := definition.Steps
				definition.Steps = []automations.Step{commands[0],
					branchIf("outer", branchTriggerCondition(true), []automations.Step{
						delayStep(
							"first",
							10,
						),
						branchChoose(branchTriggerCondition(false), branchTriggerCondition(true), []automations.Step{
							delayStep("unselected", 86400000), delayStep("second", 10)}, false),
						commands[1],
					}, []automations.Step{delayStep("else-wait", 86400000), commands[2]}), delayStep("last", 10)}
				var reached atomic.Int32
				repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
					if scripted.executionCount() != 1 && start.StepID != "last" {
						t.Error("wait started before prior Command succeeded")
					}
					reached.Add(1)
					return recordDelayStart(ctx, repository.Repository, start)
				}
				scripted.execute = func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
					if failed {
						return devices.CommandResult{}, devices.ErrInvalidCommand
					}
					if input.EntityID == commands[1].Body.(automations.CommandStep).EntityID && reached.Load() != 2 {
						t.Error("later Command preceded waits")
					}
					scripted.recordCommand(terminalCommand(t, input, devices.CommandStatusSatisfied, nil))
					return devices.CommandResult{CommandID: input.ID, Outcome: devices.OutcomeDispatched}, nil
				}
				run := startBranchRun(t, service, definition)
				if failed {
					if automations.RunStateStatus(run.State) != automations.RunFailed ||
						len(run.Executions) != 1 || len(branchDecisions(run)) != 0 ||
						scripted.executionCount() != 1 {
						t.Fatalf("prior failure = %#v", run)
					}
					return
				}
				if automations.RunStateStatus(run.State) != automations.RunSucceeded || len(run.Executions) != 7 ||
					len(branchDecisions(run)) != 2 ||
					scripted.executionCount() != 2 {
					t.Fatalf("selected traversal = %#v", run)
				}
				for _, id := range []automations.StepID{"first", "second", "last"} {
					execution := requireExecutionForStep(t, run, id)
					delay, ok := execution.Details.(automations.DelayExecutionDetails)
					if _, succeeded := delay.State.(automations.DelaySucceeded); !ok || !succeeded {
						t.Fatalf("reached delay = %#v", execution)
					}
				}
				for sequence, execution := range run.Executions {
					if execution.Sequence != sequence {
						t.Fatalf("non-global execution sequence: %#v", run.Executions)
					}
				}
				if _, reached := executionForStep(run, "unselected"); reached {
					t.Fatalf("unselected Delay was reached: %#v", run.Executions)
				}
				if _, reached := executionForStep(run, "else-wait"); reached {
					t.Fatalf("unselected Else Delay was reached: %#v", run.Executions)
				}
			},
		)
	}
}

// A5/A6: caller cancellation leaves the Run busy; service stop wakes a 24h wait.
func TestDelayBusyCallerCancellationAndShutdown(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	service, repository := delayService(t, scripted, runtimeTestDependencies())
	started := make(chan struct{})
	repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
		err := recordDelayStart(ctx, repository.Repository, start)
		close(started)
		return err
	}
	definition := runtimeDefinition(t, 1)
	definition.Steps = append([]automations.Step{delayStep("long", 86400000)}, definition.Steps...)
	record := createRuntimeAutomation(t, service, definition)
	caller, cancelCaller := context.WithCancel(context.Background())
	run, err := service.StartManualRun(caller, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	cancelCaller()
	awaitDelaySignal(t, started)
	active := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
	if automations.RunStateStatus(active.State) != automations.RunRunning ||
		!delayRunning(t, active, "long") {
		t.Fatalf("active = %#v", active)
	}
	_, err = service.StartManualRun(context.Background(), automations.ManualRunInput{AutomationID: record.ID})
	if !errors.Is(err, automations.ErrAutomationBusy) {
		t.Fatalf("manual busy = %v", err)
	}
	if len(listHistory(t, service, record.ID)) != 1 {
		t.Fatal("manual busy invented a Skip")
	}
	result, err := service.ReceiveDeviceFact(
		context.Background(),
		newObservationFact(t, definition.Triggers[0].Body.(automations.ObservationTrigger).EntityID, runtimeTestNow),
	)
	if err != nil {
		t.Fatal(err)
	}
	if result.RecordedSkips != 1 || result.StartedRuns != 0 {
		t.Fatalf("automatic busy = %#v", result)
	}
	assertDelayBusyHistory(t, service, run)
	service.StopAdmission()
	service.StopAdmission()
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err = service.Drain(ctx); err != nil {
		t.Fatal(err)
	}
	assertDelayInterrupted(
		t,
		runEntry(historyEntry(t, service, record.ID, string(run.ID))),
		automations.FailureCoreStopping,
	)
	if scripted.executionCount() != 0 {
		t.Fatal("shutdown executed later Command")
	}
}

func assertDelayBusyHistory(t *testing.T, service *automations.Service, run automations.Run) {
	t.Helper()
	history := listHistory(t, service, run.AutomationID)
	var runs, skips int
	for _, item := range history {
		switch body := item.Body.(type) {
		case automations.RunHistorySummary:
			if item.ID == string(run.ID) && body.Status == automations.RunRunning {
				runs++
			}
		case automations.SkipHistorySummary:
			entry := historyEntry(t, service, run.AutomationID, item.ID)
			if skip := skipEntry(
				entry,
			); body.Reason != automations.SkipBusy || skip == nil ||
				skip.Reason != automations.SkipBusy {
				t.Fatalf("busy Skip = %#v", entry)
			}
			skips++
		}
	}
	if len(history) != 2 || runs != 1 || skips != 1 {
		t.Fatalf("want original running Run and one busy Skip, got %#v", history)
	}
}

// A8: stop wins after expiry but before
// completion, while closure during a completion commit preserves completed evidence.
//
//nolint:gocognit // Each persistence/stop boundary has a distinct durable result in the same fixture.
func TestDelayPersistenceAndStopBoundaries(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"stop before completion", "stop during completion"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			service, repository := delayService(t, scripted, runtimeTestDependencies())
			reached, release, completed := make(chan struct{}), make(chan struct{}), make(chan struct{})
			defer close(release)
			repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
				if err := recordDelayStart(ctx, repository.Repository, start); err != nil {
					return err
				}
				close(reached)
				if boundary != "stop during completion" {
					<-release
				}
				return nil
			}
			repository.complete = func(ctx context.Context, completion automations.StepExecutionCompletion) error {
				finished := completion.Evidence.(automations.DelayFinished)
				if _, succeeded := finished.State.(automations.DelaySucceeded); succeeded {
					close(completed)
					if boundary == "stop during completion" {
						service.StopAdmission()
					}
				}
				return completeDelay(ctx, repository.Repository, completion)
			}
			definition := runtimeDefinition(t, 1)
			definition.Steps = append([]automations.Step{delayStep("wait", 300)}, definition.Steps...)
			record := createRuntimeAutomation(t, service, definition)
			run := admitDelayRun(t, service, record)
			awaitDelaySignal(t, reached)
			if boundary != "stop during completion" {
				<-time.After(350 * time.Millisecond)
				service.StopAdmission()
				release <- struct{}{}
			}
			waitForRuns(t, service)
			finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
			switch boundary {
			case "stop before completion":
				assertDelayInterrupted(t, finished, automations.FailureCoreStopping)
				select {
				case <-completed:
					t.Fatal("stop lost to elapsed timer")
				default:
				}
			case "stop during completion":
				if automations.RunStateStatus(finished.State) != automations.RunInterrupted ||
					runFailure(finished.State) == nil ||
					*runFailure(finished.State) != automations.FailureCoreStopping ||
					!delaySucceeded(t, finished, "wait") {
					t.Fatalf("committed wait = %#v", finished)
				}
			}
			if scripted.executionCount() != 0 {
				t.Fatal("closure dispatched later Command")
			}
		})
	}
}

// A7: persistence faults stop only the faulty Run, leaving unrelated waits live. No
// completion retry or later device call may hide failed or ambiguous evidence.
//
//nolint:gocognit // The failure matrix checks sibling isolation, persisted states, and no retries.
func TestDelayFaultIsScopedAndPreservesDurableOutcomes(t *testing.T) {
	t.Parallel()
	for _, fault := range []string{"start", "completion", "ambiguous completion", "unavailable"} {
		t.Run(fault, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			service, repository := delayService(t, scripted, runtimeTestDependencies())
			longStarted := make(chan struct{})
			writeErr := errors.New("injected persistence fault")
			releaseLong, faultStopped := make(chan struct{}), make(chan struct{})
			defer close(releaseLong)
			repository.interrupt = func(ctx context.Context, id automations.RunID, at time.Time) error {
				defer close(faultStopped)
				if fault == "unavailable" {
					return writeErr
				}
				return repository.Repository.InterruptRun(ctx, id, at)
			}
			var starts, completions atomic.Int32
			repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
				if start.StepID == "fault" {
					starts.Add(1)
					if fault == "start" {
						return writeErr
					}
				}
				err := recordDelayStart(ctx, repository.Repository, start)
				if start.StepID == "long" {
					close(longStarted)
					<-releaseLong
				}
				return err
			}
			repository.complete = func(ctx context.Context, completion automations.StepExecutionCompletion) error {
				if completion.StepID != "fault" {
					return completeDelay(ctx, repository.Repository, completion)
				}
				finished := completion.Evidence.(automations.DelayFinished)
				if _, succeeded := finished.State.(automations.DelaySucceeded); succeeded {
					completions.Add(1)
					if fault == "ambiguous completion" {
						if err := completeDelay(ctx, repository.Repository, completion); err != nil {
							return err
						}
					}
					return writeErr
				}
				return completeDelay(ctx, repository.Repository, completion)
			}
			longDefinition := runtimeDefinition(t, 1)
			longDefinition.Steps = append([]automations.Step{delayStep("long", 10)}, longDefinition.Steps...)
			longRecord := createRuntimeAutomation(t, service, longDefinition)
			longRun := admitDelayRun(t, service, longRecord)
			awaitDelaySignal(t, longStarted)
			definition := runtimeDefinition(t, 1)
			definition.Steps = append([]automations.Step{delayStep("fault", 10)}, definition.Steps...)
			record := createRuntimeAutomation(t, service, definition)
			run := admitDelayRun(t, service, record)
			awaitDelaySignal(t, faultStopped)
			active := runEntry(historyEntry(t, service, longRecord.ID, string(longRun.ID)))
			if automations.RunStateStatus(active.State) != automations.RunRunning ||
				!delayRunning(t, active, "long") {
				t.Fatalf("fault changed unrelated wait: %#v", active)
			}
			releaseLong <- struct{}{}
			waitForRuns(t, service)
			if !service.AdmissionOpen() || scripted.executionCount() != 1 || starts.Load() != 1 {
				t.Fatal("fault blocked sibling execution or retried affected execution")
			}
			sibling := runEntry(historyEntry(t, service, longRecord.ID, string(longRun.ID)))
			if automations.RunStateStatus(sibling.State) != automations.RunSucceeded ||
				!delaySucceeded(t, sibling, "long") {
				t.Fatalf("sibling did not finish: %#v", sibling)
			}
			finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
			if fault == "start" {
				if _, reached := executionForStep(*finished, "fault"); reached ||
					automations.RunStateStatus(finished.State) != automations.RunInterrupted ||
					*runFailure(finished.State) != automations.FailureExecutorFault ||
					completions.Load() != 0 {
					t.Fatalf("start fault = %#v", finished)
				}
				return
			}
			if completions.Load() != 1 {
				t.Fatal("completion was retried")
			}
			switch fault {
			case "completion":
				assertDelayInterrupted(t, finished, automations.FailureExecutorFault)
			case "ambiguous completion":
				if automations.RunStateStatus(finished.State) != automations.RunInterrupted ||
					!delaySucceeded(t, finished, "fault") {
					t.Fatalf("ambiguous durable state = %#v", finished)
				}
			case "unavailable":
				if automations.RunStateStatus(finished.State) != automations.RunRunning ||
					!delayRunning(t, finished, "fault") {
					t.Fatalf("unavailable durable state = %#v", finished)
				}
				assertDelayFaultRecovery(t, service, record.ID, run.ID, finished)
			}
		})
	}
}

// A8: diagnostic jumps cannot shorten or extend the native wait.
func TestDelayWallClockJumpsPreserveNativeInterval(t *testing.T) {
	t.Parallel()
	for _, jump := range []time.Duration{-48 * time.Hour, 48 * time.Hour} {
		t.Run(jump.String(), func(t *testing.T) {
			t.Parallel()
			var wallOffset atomic.Int64
			dependencies := runtimeTestDependencies()
			dependencies.Now = func() time.Time { return runtimeTestNow.Add(time.Duration(wallOffset.Load())) }
			scripted := newScriptedDevices()
			service, repository := delayService(t, scripted, dependencies)
			started := make(chan struct{})
			var begin, ended time.Time
			repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
				begin = time.Now()
				err := recordDelayStart(ctx, repository.Repository, start)
				wallOffset.Store(int64(jump))
				close(started)
				return err
			}
			repository.complete = func(ctx context.Context, completion automations.StepExecutionCompletion) error {
				ended = time.Now()
				return completeDelay(ctx, repository.Repository, completion)
			}
			definition := runtimeDefinition(t, 0)
			definition.Steps = []automations.Step{delayStep("wait", 150)}
			record := createRuntimeAutomation(t, service, definition)
			run := admitDelayRun(t, service, record)
			awaitDelaySignal(t, started)
			waitForRuns(t, service)
			elapsed := ended.Sub(begin)
			finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
			// The repository seam follows the executor's private native start.
			// Allow 10ms for that observation gap, not admission or editing work.
			if elapsed < 140*time.Millisecond || elapsed > 5*time.Second {
				t.Fatalf("native interval = %s", elapsed)
			}
			delay := requireExecutionForStep(t, *finished, "wait").Details.(automations.DelayExecutionDetails)
			delayState, succeeded := delay.State.(automations.DelaySucceeded)
			if automations.RunStateStatus(finished.State) != automations.RunSucceeded || !succeeded ||
				!delay.StartedAt.Equal(runtimeTestNow) || !delayState.CompletedAt.Equal(runtimeTestNow.Add(jump)) ||
				scripted.executionCount() != 0 || len(finished.Executions) != 1 {
				t.Fatalf("snapshot or post-wait State = %#v", finished)
			}
		})
	}
}

func TestDelayActiveSnapshotSurvivesReplacementDisablementAndDeletion(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	service, repository := delayService(t, scripted, runtimeTestDependencies())
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
		err := recordDelayStart(ctx, repository.Repository, start)
		close(started)
		<-release
		return err
	}
	definition := runtimeDefinition(t, 1)
	definition.Steps = append([]automations.Step{delayStep("wait", 10)}, definition.Steps...)
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	awaitDelaySignal(t, started)
	replacement := definition
	replacement.Enabled = false
	replacement.Steps = []automations.Step{delayStep("replacement", 86400000)}
	updated, err := service.ReplaceAutomation(context.Background(), record.ID, record.Revision, replacement)
	if err != nil {
		t.Fatal(err)
	}
	if err = service.DeleteAutomation(context.Background(), record.ID, updated.Revision); err != nil {
		t.Fatal(err)
	}
	release <- struct{}{}
	waitForRuns(t, service)
	finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
	firstCommand := requireExecutionForStep(t, *finished, definition.Steps[1].ID).Details.(automations.CommandExecutionDetails)
	firstCommandState, commandSucceeded := firstCommand.State.(automations.CommandSucceeded)
	_, commandSatisfied := firstCommandState.Outcome.(automations.SatisfiedCommand)
	if automations.RunStateStatus(finished.State) != automations.RunSucceeded ||
		!delaySucceeded(t, finished, "wait") || scripted.executionCount() != 1 ||
		!commandSucceeded || !commandSatisfied {
		t.Fatalf("active snapshot changed: %#v", finished)
	}
}

// Ambiguous writes are injected after real commits. Workers must neither retry
// nor continue; startup may interrupt active evidence but never rewrite terminal evidence.
//
//nolint:gocognit // Each ambiguity boundary has distinct durable states before and after recovery.
func TestDelayAmbiguousStartAndInterruptionRecovery(t *testing.T) {
	t.Parallel()
	for _, boundary := range []string{"start", "interruption"} {
		t.Run(boundary, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			service, repository := delayService(t, scripted, runtimeTestDependencies())
			var starts, completions atomic.Int32
			writeErr := errors.New("commit succeeded but acknowledgement failed")
			repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
				starts.Add(1)
				if err := recordDelayStart(ctx, repository.Repository, start); err != nil {
					return err
				}
				if boundary == "start" {
					return writeErr
				}
				service.StopAdmission()
				return nil
			}
			repository.complete = func(ctx context.Context, completion automations.StepExecutionCompletion) error {
				completions.Add(1)
				finished := completion.Evidence.(automations.DelayFinished)
				if _, interrupted := finished.State.(automations.DelayInterrupted); !interrupted {
					t.Error("stopped wait attempted successful completion")
				}
				if err := completeDelay(ctx, repository.Repository, completion); err != nil {
					return err
				}
				return writeErr
			}
			definition := runtimeDefinition(t, 1)
			definition.Steps = append([]automations.Step{delayStep("wait", 86400000)}, definition.Steps...)
			record := createRuntimeAutomation(t, service, definition)
			run := admitDelayRun(t, service, record)
			waitForRuns(t, service)
			finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
			if service.AdmissionOpen() != (boundary == "start") || scripted.executionCount() != 0 ||
				starts.Load() != 1 ||
				!delayInterruptedOrRunning(t, finished, "wait") || len(finished.Executions) != 1 {
				t.Fatalf("ambiguous write advanced or retried execution: %#v", finished)
			}
			var err error
			if boundary == "start" {
				if completions.Load() != 0 {
					t.Fatalf("ambiguous start durable state = %#v", finished)
				}
				assertDelayInterrupted(t, finished, automations.FailureExecutorFault)
			} else {
				if completions.Load() != 1 {
					t.Fatal("interruption retried")
				}
				assertDelayInterrupted(t, finished, automations.FailureCoreStopping)
				assertDelayAndRunCompletedTogether(t, *finished)
			}
			if err = service.InterruptActiveRuns(context.Background(), runtimeTestNow.Add(48*time.Hour)); err != nil {
				t.Fatal(err)
			}
			recovered := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
			if !reflect.DeepEqual(recovered, finished) {
				t.Fatal("recovery rewrote committed interruption")
			}
			if starts.Load() != 1 ||
				completions.Load() != int32(map[string]int{"start": 0, "interruption": 1}[boundary]) ||
				scripted.executionCount() != 0 {
				t.Fatal("recovery retried execution")
			}
		})
	}
}

func assertDelayAndRunCompletedTogether(t *testing.T, run automations.Run) {
	t.Helper()
	delay := requireExecutionForStep(t, run, "wait").Details.(automations.DelayExecutionDetails)
	completedAt, _ := automations.RunStateCompletion(run.State)
	delayState, interrupted := delay.State.(automations.DelayInterrupted)
	if !interrupted || completedAt == nil {
		t.Fatal("interruption has no terminal timestamp")
	}
	if !completedAt.Equal(delayState.CompletedAt) {
		t.Fatal("interruption timestamps differ")
	}
}

func TestDelayBranchReadsFreshStateWithoutRepeatingAdmissionConditions(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	service, repository := delayService(t, scripted, runtimeTestDependencies())
	started, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
		err := recordDelayStart(ctx, repository.Repository, start)
		close(started)
		<-release
		return err
	}
	entity := newEntityID(t)
	scripted.setEntityStateSnapshot(admissionSnapshot(admissionState(t, entity, `{"level":5}`, runtimeTestNow)))
	definition := runtimeDefinition(t, 2)
	commands := definition.Steps
	definition.Conditions = admissionConditionTree(entity, "10")
	definition.Steps = []automations.Step{
		delayStep("wait", 50),
		branchIf("fresh", *admissionConditionTree(entity, "10"), commands[:1], commands[1:]),
	}
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	awaitDelaySignal(t, started)
	scripted.setEntityStateSnapshot(admissionSnapshot(admissionState(t, entity, `{"level":20}`, runtimeTestNow)))
	release <- struct{}{}
	waitForRuns(t, service)
	finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
	if automations.RunStateStatus(finished.State) != automations.RunSucceeded || len(branchDecisions(*finished)) != 1 ||
		branchDecisions(*finished)[0].Outcome() != automations.BranchElse ||
		len(scripted.snapshotRequests()) != 2 ||
		scripted.executionCount() != 1 ||
		scripted.executions[0].EntityID != commands[1].Body.(automations.CommandStep).EntityID {
		t.Fatalf("fresh post-delay branch = %#v", finished)
	}
}

// A6: stopping during a Command leaves its context alive, then prevents the
// following delay from creating either reached evidence or a timer.
func TestDelayBoundaryAfterInFlightCommandShutdown(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	entered, release := make(chan struct{}), make(chan struct{})
	defer close(release)
	scripted.execute = func(ctx context.Context, input devices.CommandInput) (devices.CommandResult, error) {
		close(entered)
		<-release
		if ctx.Err() != nil {
			t.Error("service stop canceled the admitted device Command context")
		}
		scripted.recordCommand(terminalCommand(t, input, devices.CommandStatusSatisfied, nil))
		return devices.CommandResult{CommandID: input.ID, Outcome: devices.OutcomeDispatched}, nil
	}
	service, _ := delayService(t, scripted, runtimeTestDependencies())
	definition := runtimeDefinition(t, 2)
	definition.Steps = []automations.Step{definition.Steps[0], delayStep("unreached", 86400000), definition.Steps[1]}
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	awaitDelaySignal(t, entered)
	service.StopAdmission()
	release <- struct{}{}
	waitForRuns(t, service)
	finished := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
	if automations.RunStateStatus(finished.State) != automations.RunInterrupted || runFailure(finished.State) == nil ||
		*runFailure(finished.State) != automations.FailureCoreStopping {
		t.Fatalf("pre-delay shutdown = %#v", finished)
	}
	completed := requireExecutionForStep(t, *finished, definition.Steps[0].ID).Details.(automations.CommandExecutionDetails)
	commandState, commandSucceeded := completed.State.(automations.CommandSucceeded)
	_, commandSatisfied := commandState.Outcome.(automations.SatisfiedCommand)
	if !commandSucceeded || !commandSatisfied ||
		func() bool { _, reached := executionForStep(*finished, "unreached"); return reached }() ||
		scripted.executionCount() != 1 {
		t.Fatalf("shutdown executions = %#v", finished.Executions)
	}
}

// A7: Command reconciliation faults leave unrelated pending waits running;
// only the later explicit shutdown wakes them.
func TestDelaySurvivesCommandExecutorFaultUntilShutdown(t *testing.T) {
	t.Parallel()
	scripted := newScriptedDevices()
	scripted.getCommand = func(context.Context, devices.CommandID) (devices.CommandRecord, error) {
		return devices.CommandRecord{}, devices.ErrCommandNotFound
	}
	service, repository := delayService(t, scripted, runtimeTestDependencies())
	started := make(chan struct{})
	repository.start = func(ctx context.Context, start automations.StepExecutionRecord) error {
		err := recordDelayStart(ctx, repository.Repository, start)
		close(started)
		return err
	}
	definition := runtimeDefinition(t, 0)
	definition.Steps = []automations.Step{delayStep("long", 86400000)}
	record := createRuntimeAutomation(t, service, definition)
	run := admitDelayRun(t, service, record)
	awaitDelaySignal(t, started)
	faultRecord := createRuntimeAutomation(t, service, runtimeDefinition(t, 2))
	faultStopped := make(chan struct{})
	repository.interrupt = func(ctx context.Context, id automations.RunID, at time.Time) error {
		err := repository.Repository.InterruptRun(ctx, id, at)
		close(faultStopped)
		return err
	}
	faultRun := admitDelayRun(t, service, faultRecord)
	awaitDelaySignal(t, faultStopped)
	active := runEntry(historyEntry(t, service, record.ID, string(run.ID)))
	if !service.AdmissionOpen() || automations.RunStateStatus(active.State) != automations.RunRunning ||
		!delayRunning(t, active, "long") {
		t.Fatalf("Command fault stopped unrelated delay: %#v", active)
	}
	service.StopAdmission()
	waitForRuns(t, service)
	assertDelayInterrupted(
		t,
		runEntry(historyEntry(t, service, record.ID, string(run.ID))),
		automations.FailureCoreStopping,
	)
	finished := runEntry(historyEntry(t, service, faultRecord.ID, string(faultRun.ID)))
	failure := runFailure(finished.State)
	faultLeaves := automations.CommandLeaves(finished.Snapshot.Steps)
	if service.AdmissionOpen() || automations.RunStateStatus(finished.State) != automations.RunInterrupted ||
		failure == nil || *failure != automations.FailureExecutorFault || scripted.executionCount() != 1 ||
		len(
			faultLeaves,
		) != 2 || func() bool { _, reached := executionForStep(*finished, faultLeaves[1].ID); return reached }() {
		t.Fatalf("Command fault = %#v", finished)
	}
}
