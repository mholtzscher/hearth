package automations_test

import (
	"errors"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestDrainClosesIdleAutomationAdmission(t *testing.T) {
	t.Parallel()
	service := automations.NewService(nil, newScriptedDevices(), runtimeTestDependencies())
	id, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	for range 2 {
		if err = service.Drain(t.Context()); err != nil {
			t.Fatalf("idle Drain = %v", err)
		}
		if service.AdmissionOpen() {
			t.Fatal("idle Drain left admission open")
		}
	}
	if _, err = service.StartManualRun(
		t.Context(), automations.ManualRunInput{AutomationID: id},
	); !errors.Is(err, automations.ErrAdmissionUnavailable) {
		t.Fatalf("manual admission after idle Drain = %v", err)
	}
	_, factErr := service.ReceiveDeviceFact(t.Context(), nil)
	if !errors.Is(factErr, automations.ErrAdmissionUnavailable) {
		t.Fatalf("Fact admission after idle Drain = %v", factErr)
	}
}
