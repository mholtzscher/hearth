package automations_test

import (
	"context"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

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
	_ context.Context, _ automations.DeviceFact, _ devices.EntityStateSnapshot, _ time.Time, startupAt time.Time,
) (automations.AdmissionResult, error) {
	repository.admitCalls++
	repository.cutoff = startupAt
	return automations.AdmissionResult{}, nil
}
