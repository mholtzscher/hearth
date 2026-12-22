package automations_test

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// Reject malformed direct Service input before even the definition pre-read.
func TestReceiveDeviceFactValidationPrecedesRepositoryReads(t *testing.T) {
	t.Parallel()
	malformed := newObservationFact(t, newEntityID(t), runtimeTestNow)
	malformed.FactID = "fct_not-canonical"
	for _, fact := range []automations.DeviceFact{nil, malformed} {
		repo := &factAdmissionProbe{}
		service := automations.NewService(repo, newScriptedDevices(), runtimeTestDependencies())
		_, err := service.ReceiveDeviceFact(t.Context(), fact)
		if !errors.Is(err, automations.ErrInvalidDeviceFact) {
			t.Fatalf("fact %T: error = %v, want ErrInvalidDeviceFact", fact, err)
		}
		if repo.listCalls != 0 || repo.admitCalls != 0 {
			t.Fatalf("fact %T: definition reads = %d, admissions = %d", fact, repo.listCalls, repo.admitCalls)
		}
	}
}

func TestReceiveDeviceFactRejectsInvalidObservationJSONBeforeRepositoryReads(t *testing.T) {
	t.Parallel()
	repo := &observingAdmissionRepository{}
	service := automations.NewService(repo, newScriptedDevices(), runtimeTestDependencies())
	factID, err := devices.NewDeviceFactID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	fact := automations.ObservationFact{
		FactID: factID, ObservationID: observationID, EntityID: newEntityID(t),
		Disposition: devices.DispositionApplied, Value: devices.Value(`true false`), EmittedAt: time.Now(),
	}
	_, err = service.ReceiveDeviceFact(context.Background(), fact)
	if !errors.Is(err, automations.ErrInvalidDeviceFact) {
		t.Fatalf("error = %v, want ErrInvalidDeviceFact", err)
	}
	if calls := repo.listEnabledCalls.Load(); calls != 0 {
		t.Fatalf("definition reads = %d, want zero", calls)
	}
}

type factAdmissionProbe struct {
	automations.Repository

	listCalls, admitCalls int
	cutoff                time.Time
}

func (repository *factAdmissionProbe) ListEnabledAutomations(context.Context) ([]automations.Record, error) {
	repository.listCalls++
	return nil, nil
}

func (repository *factAdmissionProbe) AdmitDeviceFact(
	_ context.Context,
	_ automations.DeviceFact,
	_ devices.EntityStateSnapshot,
	_ time.Time,
	startupAt time.Time,
	_ *time.Location,
) (automations.AdmissionResult, error) {
	repository.admitCalls++
	repository.cutoff = startupAt
	return automations.AdmissionResult{}, nil
}
