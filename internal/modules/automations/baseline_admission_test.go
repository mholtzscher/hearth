package automations_test

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

// baselineRetryRepository reports one missing Baseline before accepting the
// prepared set, proving the Service retries within the admission deadline.
type baselineRetryRepository struct {
	automations.Repository

	calls      int
	prepared   bool
	definition automations.Definition
}

func (repository *baselineRetryRepository) ListEnabledAutomations(
	context.Context,
) ([]automations.Record, error) {
	return []automations.Record{{ID: "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab", Revision: 1,
		Definition: repository.definition}}, nil
}

func (repository *baselineRetryRepository) AdmitDeviceFact(
	_ context.Context,
	_ automations.DeviceFact,
	_ devices.EntityStateSnapshot,
	baselines automations.Baselines,
	_, _ time.Time,
) (automations.AdmissionResult, error) {
	repository.calls++
	if repository.calls == 1 {
		return automations.AdmissionResult{}, &automations.BaselineRequiredError{
			Keys: []automations.BaselineKey{{
				EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", Pointer: "",
				HourStart: time.Date(2026, 12, 9, 12, 0, 0, 0, time.UTC),
			}},
		}
	}
	repository.prepared = len(baselines) == 1
	return automations.AdmissionResult{}, nil
}

type openAdmissionDevices struct{ automations.AutomationDevices }

func (openAdmissionDevices) CommandAdmissionOpen() bool { return true }

func TestReceiveDeviceFactRetriesAfterMissingBaseline(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 12, 9, 12, 15, 0, 0, time.UTC)
	repository := &baselineRetryRepository{definition: automations.Definition{
		Name: "Baseline", Enabled: true,
		Triggers: []automations.Trigger{{ID: "baseline", Body: automations.HeldBaselineTrigger{
			EntityID: "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab", Pointer: "",
			Direction: automations.BaselineAbove, Deviations: 3, ForSeconds: 60,
		}}},
	}}
	history := &baselineHistoryFake{samples: map[time.Time]float64{}}
	service := automations.NewService(repository, openAdmissionDevices{},
		automations.Dependencies{
			History: history, HouseholdLocation: time.UTC,
			Now: func() time.Time { return at }, HeldStateStartupAt: at.Add(-time.Minute),
		})
	_, err := service.ReceiveDeviceFact(context.Background(), automations.ObservationFact{
		FactID:        "fct_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		EntityID:      "ent_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		ObservationID: "obs_01890f47-7a6b-7c4d-8e9f-0123456789ab",
		Disposition:   devices.DispositionApplied, Value: devices.Value("15"), EmittedAt: at,
	})
	if err != nil {
		t.Fatal(err)
	}
	if repository.calls != 2 || !repository.prepared {
		t.Fatalf(
			"admission calls=%d prepared=%t, want one retry with a Baseline",
			repository.calls,
			repository.prepared,
		)
	}
}
