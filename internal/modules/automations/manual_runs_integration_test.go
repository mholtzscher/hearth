//go:build integration

package automations_test

import (
	"context"
	"errors"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestTriggerlessDefinitionCanBeReplacedAndRunWhenDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	service, _ := newRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	definition := runtimeDefinition(t, 1)
	definition.Enabled = false
	definition.Triggers = nil
	record := createRuntimeAutomation(t, service, definition)
	stored, err := service.GetAutomation(ctx, record.ID)
	if err != nil || stored.Definition.Triggers == nil || len(stored.Definition.Triggers) != 0 {
		t.Fatalf("stored definition = %#v, error = %v", stored, err)
	}
	stored.Definition.Name = "Reusable replacement"
	stored, err = service.ReplaceAutomation(ctx, stored.ID, stored.Revision, stored.Definition)
	if err != nil || len(stored.Definition.Triggers) != 0 {
		t.Fatalf("replacement = %#v, error = %v", stored, err)
	}
	if _, err = service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID}); err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	history := listHistory(t, service, record.ID)
	if len(history) != 1 {
		t.Fatalf("history = %#v, want one Run", history)
	}
	body, ok := history[0].Body.(automations.RunHistorySummary)
	if !ok || body.Status != automations.RunSucceeded {
		t.Fatalf("history = %#v, want succeeded Run", history[0])
	}
}

// Each accepted manual start creates a distinct snapshot, even when disabled.
func TestStartManualRunCreatesDistinctRunsEvenWhenDisabled(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	definition := runtimeDefinition(t, 2)
	definition.Enabled = false
	record := createRuntimeAutomation(t, service, definition)

	first, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)
	second, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID})
	if err != nil {
		t.Fatal(err)
	}
	waitForRuns(t, service)

	if first.ID == second.ID {
		t.Fatalf("manual Runs share identity %s", first.ID)
	}
	for _, run := range []automations.Run{first, second} {
		if automations.CauseSource(run.Cause) != automations.RunSourceManual {
			t.Fatalf("run source = %q, want manual", automations.CauseSource(run.Cause))
		}
		if causeFact(run.Cause) != nil || len(run.MatchedTriggerIDs) != 0 {
			t.Fatalf("manual run carries fact provenance: %#v", run)
		}
		if run.Revision != record.Revision || run.AutomationName != record.Definition.Name {
			t.Fatalf("run snapshot metadata = %#v", run)
		}
	}
	history := listHistory(t, service, record.ID)
	if len(history) != 2 {
		t.Fatalf("history entries = %d, want 2", len(history))
	}
	for _, summary := range history {
		body, ok := summary.Body.(automations.RunHistorySummary)
		if !ok || body.Status != automations.RunSucceeded {
			t.Fatalf("history summary = %#v", summary)
		}
	}
}

// A busy manual start must return automation_busy without writing history.
func TestStartManualRunBusyReturns409WithoutHistory(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	gate := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	scripted.block = gate
	scripted.onStart = func(devices.CommandInput) { once.Do(func() { close(started) }) }
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))

	if _, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID}); err != nil {
		t.Fatal(err)
	}
	<-started
	if _, err := service.StartManualRun(
		ctx, automations.ManualRunInput{AutomationID: record.ID},
	); !errors.Is(err, automations.ErrAutomationBusy) {
		t.Fatalf("busy start error = %v, want ErrAutomationBusy", err)
	}
	history := listHistory(t, service, record.ID)
	if len(history) != 1 {
		t.Fatalf("busy manual start wrote history: %#v", history)
	}
	if _, ok := history[0].Body.(automations.RunHistorySummary); !ok {
		t.Fatalf("busy manual start history = %#v, want Run", history)
	}
	close(gate)
	waitForRuns(t, service)
}

// Either closed admission gate must refuse the start without creating a Run.
func TestStartManualRunRefusesClosedAdmission(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	for _, test := range []struct {
		name   string
		closer func(*automations.Service, *scriptedDevices)
	}{
		{"automation admission", func(service *automations.Service, _ *scriptedDevices) {
			service.StopAdmission()
		}},
		{"command admission", func(_ *automations.Service, scripted *scriptedDevices) {
			scripted.setCommandAdmissionOpen(false)
		}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			scripted := newScriptedDevices()
			service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
			record := createRuntimeAutomation(t, service, runtimeDefinition(t, 1))
			test.closer(service, scripted)
			if _, err := service.StartManualRun(ctx, automations.ManualRunInput{AutomationID: record.ID}); !errors.Is(
				err, automations.ErrAdmissionUnavailable,
			) {
				t.Fatalf("closed admission error = %v, want ErrAdmissionUnavailable", err)
			}
			if history := listHistory(t, service, record.ID); len(history) != 0 {
				t.Fatalf("closed admission wrote history: %#v", history)
			}
			// Refusal at the Command gate must release the Automation reservation.
			waiting, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			defer cancel()
			if err := service.Drain(waiting); err != nil {
				t.Fatalf("Drain after refused admission = %v, want nil", err)
			}
		})
	}
}

// An unknown Automation must return ErrAutomationNotFound without writing history.
func TestStartManualRunUnknownAutomation(t *testing.T) {
	t.Parallel()
	service, _ := newRuntimeService(t, newScriptedDevices(), runtimeTestDependencies())
	missing, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	if _, err = service.StartManualRun(
		context.Background(), automations.ManualRunInput{AutomationID: missing},
	); !errors.Is(err, automations.ErrAutomationNotFound) {
		t.Fatalf("unknown automation error = %v, want ErrAutomationNotFound", err)
	}
	if history := listHistory(t, service, missing); len(history) != 0 {
		t.Fatalf("unknown automation wrote history: %#v", history)
	}
}
