package sqlite_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestCoreMetadataPreconditionsAreNotInvalidInput(t *testing.T) {
	t.Parallel()
	repository := automationssqlite.NewAutomationRepository(
		nil,
		automations.Dependencies{},
		automations.DiscardRunCompleted,
	)
	id, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	runID, err := automations.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	at := time.Now().UTC()
	fact := automations.ObservationFact{
		FactID:        "fct_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		EntityID:      newEntityID(t),
		Disposition:   devices.DispositionApplied,
		Value:         devices.Value(`true`),
		EmittedAt:     at,
	}
	ctx := t.Context()
	for name, check := range map[string]func() error{
		"Fact admission time": func() error {
			_, e := repository.AdmitDeviceFact(ctx, fact, devices.EntityStateSnapshot{}, time.Time{}, at, time.UTC)
			return e
		},
		"Fact startup time": func() error {
			_, e := repository.AdmitDeviceFact(ctx, fact, devices.EntityStateSnapshot{}, at, time.Time{}, time.UTC)
			return e
		},
		"manual admission time": func() error {
			_, e := repository.AdmitManualRun(ctx, automations.ManualRunInput{AutomationID: id}, devices.EntityStateSnapshot{}, time.Time{}, time.UTC)
			return e
		},
		"schedule activation time": func() error { return repository.InitializeScheduleWatermark(ctx, time.Time{}) },
		"schedule preflight time":  func() error { _, e := repository.ScheduleMinuteProcessed(ctx, time.Time{}); return e },
		"schedule admission time": func() error {
			_, e := repository.AdmitDueSchedules(ctx, devices.EntityStateSnapshot{}, automations.ScheduleTick{Location: time.UTC})
			return e
		},
		"schedule location": func() error {
			_, e := repository.AdmitDueSchedules(ctx, devices.EntityStateSnapshot{}, automations.ScheduleTick{At: at})
			return e
		},
		"held selection time": func() error { _, e := repository.ListDueSequenceConditions(ctx, time.Time{}, 1); return e },
		"held admission cutoff": func() error {
			_, _, e := repository.AdmitDueSequences(ctx, devices.EntityStateSnapshot{}, time.Time{}, at, time.UTC, 1)
			return e
		},
		"held evaluation time": func() error {
			_, _, e := repository.AdmitDueSequences(ctx, devices.EntityStateSnapshot{}, at, time.Time{}, time.UTC, 1)
			return e
		},
		"interruption time": func() error { return repository.InterruptRun(ctx, runID, time.Time{}) },
		"startup recovery time": func() error {
			return repository.InterruptActiveRuns(ctx, time.Time{}, automations.FailureCoreRestarted)
		},
		"retention cutoff": func() error { _, e := repository.DeleteHistoryBefore(ctx, time.Time{}, 1); return e },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			failure := check()
			if failure == nil || errors.Is(failure, automations.ErrInvalidAutomation) ||
				errors.Is(
					failure,
					automations.ErrInvalidDeviceFact,
				) || errors.Is(failure, automations.ErrAutomationNotFound) || errors.Is(failure, automations.ErrAdmissionUnavailable) {
				t.Fatalf("Core-owned precondition error=%v, want internal failure", failure)
			}
		})
	}
}

func TestCoreMetadataChecksPreserveInputValidation(t *testing.T) {
	t.Parallel()
	repository := automationssqlite.NewAutomationRepository(
		nil,
		automations.Dependencies{},
		automations.DiscardRunCompleted,
	)
	ctx := t.Context()
	if _, err := repository.AdmitDeviceFact(
		ctx,
		nil,
		devices.EntityStateSnapshot{},
		time.Time{},
		time.Time{},
		time.UTC,
	); !errors.Is(
		err,
		automations.ErrInvalidDeviceFact,
	) {
		t.Fatalf("malformed Fact lost wire classification: %v", err)
	}
	for name, check := range map[string]func() error{
		"manual identity": func() error {
			_, e := repository.AdmitManualRun(ctx, automations.ManualRunInput{AutomationID: "bad"}, devices.EntityStateSnapshot{}, time.Time{}, time.UTC)
			return e
		},
		"held selection limit": func() error { _, e := repository.ListDueSequenceConditions(ctx, time.Time{}, 0); return e },
		"held admission limit": func() error {
			_, _, e := repository.AdmitDueSequences(ctx, devices.EntityStateSnapshot{}, time.Time{}, time.Time{}, time.UTC, 0)
			return e
		},
		"retention limit":       func() error { _, e := repository.DeleteHistoryBefore(ctx, time.Time{}, 0); return e },
		"interruption identity": func() error { return repository.InterruptRun(ctx, "bad", time.Time{}) },
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			if failure := check(); !errors.Is(failure, automations.ErrInvalidAutomation) {
				t.Fatalf("malformed input lost classification: %v", failure)
			}
		})
	}
}
