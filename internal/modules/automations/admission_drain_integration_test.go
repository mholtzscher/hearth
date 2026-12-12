//go:build integration

package automations_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
)

// Drain must track a manual admission before commit, then join its worker
// as it drains with core_stopping.
func TestDrainJoinsManualAdmissionInFlightAtStop(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	dependencies := runtimeTestDependencies()
	blocking := newBlockingAdmissionRepository(
		automationssqlite.NewAutomationRepository(
			openAutomationDatabase(t),
			dependencies,
			automations.DiscardRunCompleted,
		),
	)
	service := automations.NewService(blocking, scripted, dependencies)
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))

	run := drainDuringAdmission(t, service, blocking, func() (automations.Run, error) {
		return service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	})
	entry := historyEntry(t, service, record.ID, string(run.ID))
	if runEntry(entry) == nil || automations.RunStateStatus(runEntry(entry).State) != automations.RunInterrupted ||
		runFailure(runEntry(entry).State) == nil ||
		*runFailure(runEntry(entry).State) != automations.FailureCoreStopping {
		t.Fatalf("in-flight manual Run = %#v, want interrupted/core_stopping", runEntry(entry))
	}
	if scripted.executionCount() != 0 {
		t.Fatalf("drain executed %d Commands, want 0", scripted.executionCount())
	}
}

// Closing admission mid-transaction must still let Drain join every resulting Run.
func TestDrainJoinsFactFanOutAdmissionInFlightAtStop(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	dependencies := runtimeTestDependencies()
	blocking := newBlockingAdmissionRepository(
		automationssqlite.NewAutomationRepository(
			openAutomationDatabase(t),
			dependencies,
			automations.DiscardRunCompleted,
		),
	)
	service := automations.NewService(blocking, scripted, dependencies)
	entity := newEntityID(t)
	first := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))
	second := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))

	fact := newObservationFact(t, entity, runtimeTestNow)
	drainDuringAdmission(t, service, blocking, func() (automations.AdmissionOutcome, error) {
		return service.ReceiveDeviceFact(ctx, fact)
	})
	for _, record := range []automations.Record{first, second} {
		history := listHistory(t, service, record.ID)
		if len(history) != 1 || history[0].Body.(automations.RunHistorySummary).Status != automations.RunInterrupted {
			t.Fatalf("automation %s history = %#v, want one interrupted Run", record.ID, history)
		}
		entry := historyEntry(t, service, record.ID, history[0].ID)
		if runEntry(entry) == nil || runFailure(runEntry(entry).State) == nil ||
			*runFailure(runEntry(entry).State) != automations.FailureCoreStopping {
			t.Fatalf("automation %s Run = %#v, want core_stopping", record.ID, runEntry(entry))
		}
	}
	if scripted.executionCount() != 0 {
		t.Fatalf("drain executed %d Commands, want 0", scripted.executionCount())
	}
}

type drainWaitContext struct {
	context.Context

	release func()
}

// Release the transaction only once Drain has selected the admission group
// it will wait on. The same waiter must join the resulting Run workers.
func (ctx drainWaitContext) Done() <-chan struct{} {
	ctx.release()
	return ctx.Context.Done()
}

func requireDrainJoinsAdmission(t *testing.T, service *automations.Service, release chan<- struct{}) {
	t.Helper()
	unblock := sync.OnceFunc(func() { close(release) })
	defer unblock()
	requireDrainBeforeRelease(t, service, unblock)
}

func drainDuringAdmission[T any](
	t *testing.T,
	service *automations.Service,
	blocking *blockingAdmissionRepository,
	admit func() (T, error),
) T {
	t.Helper()
	unblock := sync.OnceFunc(func() { close(blocking.release) })
	done := make(chan struct{})
	t.Cleanup(func() {
		service.StopAdmission()
		unblock()
		waiting, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		select {
		case <-done:
		case <-waiting.Done():
			t.Error("admission worker did not exit during cleanup")
		}
		if err := service.Drain(waiting); err != nil {
			t.Errorf("Drain during cleanup: %v", err)
		}
	})

	var result T
	var err error
	go func() {
		defer close(done)
		result, err = admit()
	}()
	select {
	case <-blocking.entered:
	case <-done:
		t.Fatalf("admission returned before repository entry: %v", err)
	case <-time.After(5 * time.Second):
		t.Fatal("admission did not enter the repository")
	}

	requireDrainBeforeRelease(t, service, unblock)
	select {
	case <-done:
		if err != nil {
			t.Fatalf("admission after release: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("admission did not return after release")
	}
	return result
}

func requireDrainBeforeRelease(t *testing.T, service *automations.Service, unblock func()) {
	t.Helper()
	service.StopAdmission()
	bounded, cancel := context.WithTimeout(t.Context(), 50*time.Millisecond)
	blockedErr := service.Drain(bounded)
	cancel()
	if !errors.Is(blockedErr, context.DeadlineExceeded) {
		t.Fatalf("Drain while admission was blocked = %v, want context.DeadlineExceeded", blockedErr)
	}

	waiting, stop := context.WithTimeout(t.Context(), 5*time.Second)
	defer stop()
	if err := service.Drain(drainWaitContext{Context: waiting, release: unblock}); err != nil {
		t.Fatalf("Drain after admission release = %v, want nil", err)
	}
}
