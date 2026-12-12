//go:build integration

package automations_test

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// One fresh Fact starts all matching Automations; retained receipts prevent
// a republished duplicate from starting more Runs.
func TestReceiveDeviceFactFanOutAndDedupe(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	entity := newEntityID(t)
	first := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))
	second := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))
	fact := newObservationFact(t, entity, runtimeTestNow)

	outcome, err := service.ReceiveDeviceFact(ctx, fact)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.MatchedAutomations != 2 || outcome.StartedRuns != 2 ||
		outcome.RecordedSkips != 0 || outcome.DuplicateOutcomes != 0 {
		t.Fatalf("first admission outcome = %#v", outcome)
	}
	waitForRuns(t, service)

	duplicate, err := service.ReceiveDeviceFact(ctx, fact)
	if err != nil {
		t.Fatal(err)
	}
	if duplicate.DuplicateOutcomes != 2 || duplicate.StartedRuns != 0 {
		t.Fatalf("duplicate admission outcome = %#v", duplicate)
	}
	if scripted.executionCount() != 2 {
		t.Fatalf("executions = %d, want 2", scripted.executionCount())
	}
	for _, id := range []automations.AutomationID{first.ID, second.ID} {
		history := listHistory(t, service, id)
		if len(history) != 1 || history[0].Body.(automations.RunHistorySummary).Status != automations.RunSucceeded {
			t.Fatalf("automation %s history = %#v", id, history)
		}
	}
}

// Staleness takes precedence over busy when classifying a matching Fact.
func TestReceiveDeviceFactStaleBeforeBusy(t *testing.T) {
	t.Parallel()
	ctx := context.Background()
	scripted := newScriptedDevices()
	gate := make(chan struct{})
	started := make(chan struct{})
	var once sync.Once
	scripted.block = gate
	scripted.onStart = func(devices.CommandInput) { once.Do(func() { close(started) }) }
	service, _ := newRuntimeService(t, scripted, runtimeTestDependencies())
	entity := newEntityID(t)
	record := createRuntimeAutomation(t, service, runtimeDefinitionFor(t, entity))

	fresh := newObservationFact(t, entity, runtimeTestNow)
	if _, err := service.ReceiveDeviceFact(ctx, fresh); err != nil {
		t.Fatal(err)
	}
	defer func() {
		close(gate)
		waitForRuns(t, service)
	}()
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("first Command did not start")
	}

	stale := newObservationFact(t, entity, runtimeTestNow.Add(-31*time.Second))
	outcome, err := service.ReceiveDeviceFact(ctx, stale)
	if err != nil {
		t.Fatal(err)
	}
	if outcome.RecordedSkips != 1 || outcome.StartedRuns != 0 {
		t.Fatalf("stale admission outcome = %#v", outcome)
	}
	history := listHistory(t, service, record.ID)
	if len(history) != 2 {
		t.Fatalf("history entries = %d, want run and skip", len(history))
	}
	skip := requireFactSkip(t, history, stale.FactID, automations.SkipStaleFact)
	entry := historyEntry(t, service, record.ID, skip.ID)
	if skipEntry(entry) == nil || skipEntry(entry).Reason != automations.SkipStaleFact {
		t.Fatalf("skip detail = %#v", entry)
	}
	if len(skipEntry(entry).MatchedTriggers) != 1 || skipEntry(entry).MatchedTriggers[0].ID != "trigger" {
		t.Fatalf("skip matched triggers = %#v", skipEntry(entry).MatchedTriggers)
	}

	busy := newObservationFact(t, entity, runtimeTestNow)
	outcome, err = service.ReceiveDeviceFact(ctx, busy)
	if err != nil || outcome.RecordedSkips != 1 || outcome.StartedRuns != 0 {
		t.Fatalf("busy admission outcome = %#v, %v", outcome, err)
	}
	history = listHistory(t, service, record.ID)
	if len(history) != 3 {
		t.Fatalf("history entries = %d, want run and two skips", len(history))
	}
	requireFactSkip(t, history, busy.FactID, automations.SkipBusy)
}

func requireFactSkip(
	t *testing.T, history []automations.HistorySummary, factID devices.DeviceFactID, reason automations.SkipReason,
) automations.HistorySummary {
	t.Helper()
	for _, summary := range history {
		cause, ok := summary.Cause.(automations.DeviceFactCause)
		if !ok || automations.FactID(cause.Fact) != factID {
			continue
		}
		if summary.Body != (automations.SkipHistorySummary{Reason: reason}) {
			t.Fatalf("Fact %s history = %#v, want skip %s", factID, summary, reason)
		}
		return summary
	}
	t.Fatalf("missing %s skip for Fact %s", reason, factID)
	return automations.HistorySummary{}
}
