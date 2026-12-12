package automations_test

import (
	"errors"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestScheduleConfigurationPreconditionsAreInternal(t *testing.T) {
	t.Parallel()
	for _, missing := range []string{"activation location", "activation time", "processing location"} {
		t.Run(missing, func(t *testing.T) {
			t.Parallel()
			dependencies := automations.Dependencies{}
			at := time.Now().UTC()
			if missing == "activation time" {
				at = time.Time{}
				dependencies.HouseholdLocation = time.UTC
			}
			service := automations.NewService(nil, &stubAutomationDevices{}, dependencies)
			var err error
			if missing == "processing location" {
				_, err = service.ProcessDueSchedules(t.Context())
			} else {
				err = service.InitializeSchedules(t.Context(), at)
			}
			if err == nil || errors.Is(err, automations.ErrInvalidAutomation) ||
				errors.Is(err, automations.ErrAdmissionUnavailable) {
				t.Fatalf("schedule precondition error=%v, want internal failure", err)
			}
		})
	}
	t.Run("Command closure precedes missing location", func(t *testing.T) {
		t.Parallel()
		scripted := newScriptedDevices()
		scripted.setCommandAdmissionOpen(false)
		service := automations.NewService(nil, scripted, automations.Dependencies{})
		if _, err := service.ProcessDueSchedules(t.Context()); !errors.Is(err, automations.ErrAdmissionUnavailable) {
			t.Fatalf("closed Command admission = %v", err)
		}
	})
	t.Run("Automation stopped with Command admission open", func(t *testing.T) {
		t.Parallel()
		service := automations.NewService(
			nil,
			&stubAutomationDevices{},
			automations.Dependencies{HouseholdLocation: time.UTC},
		)
		service.StopAdmission()
		if service.AdmissionOpen() {
			t.Fatal("Automation admission remained open after StopAdmission")
		}
		if _, err := service.ProcessDueSchedules(t.Context()); !errors.Is(err, automations.ErrAdmissionUnavailable) {
			t.Fatalf("closed Automation admission = %v", err)
		}
	})
}
