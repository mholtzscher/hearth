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

	admitted := make(chan automations.Run, 1)
	admitFailed := make(chan error, 1)
	go func() {
		run, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
		if err != nil {
			admitFailed <- err
			return
		}
		admitted <- run
	}()
	<-blocking.entered

	// Admission closes while the transaction is still in flight. The reservation
	// it already holds must keep Drain blocked until the Run drains.
	requireDrainJoinsAdmission(t, service, blocking.release)
	select {
	case err := <-admitFailed:
		t.Fatalf("StartManualRun = %v, want a committed Run", err)
	case run := <-admitted:
		entry := historyEntry(t, service, record.ID, string(run.ID))
		if runEntry(entry) == nil || automations.RunStateStatus(runEntry(entry).State) != automations.RunInterrupted ||
			runFailure(runEntry(entry).State) == nil ||
			*runFailure(runEntry(entry).State) != automations.FailureCoreStopping {
			t.Fatalf("in-flight manual Run = %#v, want interrupted/core_stopping", runEntry(entry))
		}
	case <-time.After(5 * time.Second):
		t.Fatal("StartManualRun did not return after release")
	}
	if scripted.executionCount() != 0 {
		t.Fatalf("drain executed %d Commands, want 0", scripted.executionCount())
	}
}

// Drain must track a Fact admission before commit and join every Run it starts.
func TestDrainJoinsFactAdmissionInFlightAtStop(t *testing.T) {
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
	record := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))

	admitFailed := make(chan error, 1)
	go func() {
		_, err := service.ReceiveDeviceFact(ctx, newObservationFact(t, entity, runtimeTestNow))
		admitFailed <- err
	}()
	<-blocking.entered

	requireDrainJoinsAdmission(t, service, blocking.release)
	if err := <-admitFailed; err != nil {
		t.Fatalf("ReceiveDeviceFact = %v, want a committed admission", err)
	}
	history := listHistory(t, service, record.ID)
	if len(history) != 1 || history[0].Body.(automations.RunHistorySummary).Status != automations.RunInterrupted {
		t.Fatalf("in-flight fact Run history = %#v, want one interrupted Run", history)
	}
	entry := historyEntry(t, service, record.ID, history[0].ID)
	if runEntry(entry) == nil || runFailure(runEntry(entry).State) == nil ||
		*runFailure(runEntry(entry).State) != automations.FailureCoreStopping {
		t.Fatalf("in-flight fact Run = %#v, want core_stopping", runEntry(entry))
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

	admitFailed := make(chan error, 1)
	go func() {
		_, err := service.ReceiveDeviceFact(ctx, newObservationFact(t, entity, runtimeTestNow))
		admitFailed <- err
	}()
	<-blocking.entered

	requireDrainJoinsAdmission(t, service, blocking.release)
	if err := <-admitFailed; err != nil {
		t.Fatalf("ReceiveDeviceFact = %v, want a committed admission", err)
	}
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

// A refused admission must release its reservation rather than block Drain.
func TestDrainReturnsWhenRefusedAdmissionReservationReleases(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))

	// The device gate is closed, so the admission reserves and then abandons its
	// slot without committing a Run.
	scripted.setCommandAdmissionOpen(false)
	if _, err := service.StartManualRun(
		ctx, automations.ManualRunInput{AutomationID: record.ID},
	); err == nil {
		t.Fatal("StartManualRun with a closed device gate created a Run")
	}
	waiting, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := service.Drain(waiting); err != nil {
		t.Fatalf("Drain after a refused admission = %v, want nil", err)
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
