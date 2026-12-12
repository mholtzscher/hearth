package automations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

//nolint:gochecknoglobals // Fixed fixture instant shared by every model invariant case.
var modelTestTime = time.Date(2026, 9, 1, 12, 0, 0, 0, time.UTC)

func validDomainDefinition(t *testing.T) automations.Definition {
	t.Helper()
	return automations.Definition{
		Name:    "Office light",
		Enabled: true,
		Triggers: []automations.Trigger{{ID: "occupied_and_warm", Body: automations.ObservationTrigger{
			EntityID:     newEntityID(t),
			Dispositions: []devices.ObservationDisposition{devices.DispositionApplied},
			Comparisons: []automations.ObservationComparison{
				{Pointer: "/temperature", Operator: automations.ComparisonGreaterThan, Operand: []byte("20")},
			},
		}}},
		Steps: []automations.Step{
			{
				ID: "light_on",
				Body: automations.CommandStep{
					EntityID:      newEntityID(t),
					OperationName: devices.OperationNameSet,
					Parameters:    literalJSON(`{"value":true}`),
				},
			},
		},
	}
}

// Completion boundaries reject nil, pointer, and incomplete outcomes.
func TestCompletionRejectsInvalidOutcomeValues(t *testing.T) {
	t.Parallel()
	failure := "command_failed"
	commandID, commandErr := devices.NewCommandID()
	if commandErr != nil {
		t.Fatal(commandErr)
	}
	correlationID, err := devices.NewCorrelationID()
	if err != nil {
		t.Fatal(err)
	}
	reservation := automations.CommandReservation{CommandID: commandID, CorrelationID: correlationID}
	otherID, err := devices.NewCommandID()
	if err != nil {
		t.Fatal(err)
	}
	for _, state := range []automations.CommandExecutionState{
		nil,
		automations.CommandSucceeded{
			CompletedAt: modelTestTime, Reservation: reservation, Outcome: automations.SatisfiedCommand{},
		},
		automations.CommandSucceeded{
			CompletedAt: modelTestTime, Reservation: reservation,
			Outcome: automations.SatisfiedCommand{VerifiedCommandID: otherID},
		},
		automations.CommandFailed{CompletedAt: modelTestTime, FailureCode: failure},
		automations.CommandFailed{CompletedAt: modelTestTime, Reservation: reservation},
		automations.CommandFailed{
			CompletedAt: modelTestTime, Reservation: reservation, FailureCode: failure, VerifiedCommandID: &otherID,
		},
		automations.CommandInterrupted{CompletedAt: modelTestTime},
		automations.CommandInterrupted{CompletedAt: modelTestTime, Reservation: &reservation},
		automations.CommandInterrupted{
			CompletedAt: modelTestTime, Reservation: &reservation,
			FailureCode: automations.FailureCoreStopping, VerifiedCommandID: &otherID,
		},
	} {
		if err = automations.ValidateCommandExecutionState(state); !errors.Is(
			err,
			automations.ErrInvalidAutomation,
		) {
			t.Fatalf("command state %#v: %v, want invalid automation", state, err)
		}
	}
	for _, completion := range []automations.RunCompletion{
		{},
		{Outcome: &automations.SucceededRun{}},
		{Outcome: automations.FailedRun{}},
		{Outcome: automations.InterruptedRun{}},
	} {
		if err = automations.ValidateRunCompletion(completion); !errors.Is(err, automations.ErrInvalidAutomation) {
			t.Fatalf("run completion %#v: %v, want invalid automation", completion, err)
		}
	}
	if err = automations.ValidateCommandExecutionState(automations.CommandSucceeded{
		CompletedAt: modelTestTime, Reservation: reservation,
		Outcome: automations.SatisfiedCommand{VerifiedCommandID: commandID},
	}); err != nil {
		t.Fatalf("valid successful command: %v", err)
	}
	if err = automations.ValidateCommandExecutionState(automations.CommandInterrupted{
		CompletedAt: modelTestTime, FailureCode: automations.FailureCoreStopping,
	}); err != nil {
		t.Fatalf("valid interruption before reservation: %v", err)
	}
	if err = automations.ValidateRunCompletion(automations.RunCompletion{
		Outcome: automations.FailedRun{FailureCode: failure},
	}); err != nil {
		t.Fatalf("valid failed run: %v", err)
	}
}

func newModelObservationFact(t *testing.T) automations.ObservationFact {
	t.Helper()
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	return automations.ObservationFact{
		FactID:        factID,
		EntityID:      newEntityID(t),
		Disposition:   devices.DispositionApplied,
		ObservationID: observationID,
		Value:         devices.Value(`true`),
		EmittedAt:     modelTestTime,
	}
}

// Admission snapshots preserve definition order and isolate the caller's matched IDs.
func TestNewRunSnapshotInitializesEmptyExecutions(t *testing.T) {
	t.Parallel()
	id, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	runID, err := automations.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	definition := validDomainDefinition(t)
	definition.Steps = append(definition.Steps, delayNode("wait", 300000))
	definition.Steps = append(
		definition.Steps,
		automations.Step{
			ID: "light_off",
			Body: automations.CommandStep{
				EntityID:      newEntityID(t),
				OperationName: devices.OperationNameSet,
				Parameters:    literalJSON(`{"value":false}`),
			},
		},
	)
	definition, err = automations.NormalizeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	matched := []automations.TriggerID{"occupied_and_warm"}
	fact := newModelObservationFact(t)
	run := automations.NewRunSnapshot(automations.Record{ID: id, Revision: 2, Definition: definition},
		runID, automations.DeviceFactCause{Fact: fact}, matched, automations.NotConfiguredDecision(), modelTestTime)
	matched[0] = "changed"
	if automations.CauseSource(run.Cause) != automations.RunSourceDeviceFact ||
		len(run.MatchedTriggerIDs) != 1 || run.MatchedTriggerIDs[0] != "occupied_and_warm" ||
		automations.RunStateStatus(run.State) != automations.RunRunning {
		t.Fatalf("admitted run = %#v", run)
	}
	if steps := run.Snapshot.Steps; len(steps) != 3 ||
		steps[0].ID != "light_on" || steps[1].ID != "wait" || steps[2].ID != "light_off" {
		t.Fatalf("snapshot steps = %#v, want light_on, wait, light_off", steps)
	}
	if run.Executions == nil || len(run.Executions) != 0 {
		t.Fatalf("initial sparse executions = %#v", run.Executions)
	}
}

func TestNewRunSnapshotDelayOnlyHasSparseTrace(t *testing.T) {
	t.Parallel()
	definition := branchingFixture(t)
	definition.Steps = []automations.Step{delayNode("wait", 86400000)}
	definition, err := automations.NormalizeDefinition(definition)
	if err != nil {
		t.Fatal(err)
	}
	run := automations.NewRunSnapshot(automations.Record{Definition: definition},
		"", automations.ManualCause{}, nil, automations.NotConfiguredDecision(), modelTestTime)
	if automations.RunStateStatus(run.State) != automations.RunRunning || len(run.Executions) != 0 {
		t.Fatalf("delay-only snapshot = %#v", run)
	}
	if run.Snapshot.Steps[0].Body.(automations.DelayStep).DurationMS != 86400000 {
		t.Fatalf("snapshot lost delay duration: %#v", run.Snapshot)
	}
}
