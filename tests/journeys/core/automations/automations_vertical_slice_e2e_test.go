//go:build e2e

package automations_test

import (
	"context"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

func TestAutomationFactDrivesCommandThroughCore(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	server := coreharness.StartNATS(t)
	core := coreharness.Start(t, coreharness.Config(t, server.ClientURL()))
	httpAddress := core.Address

	entityAdapter := startSliceAdapter(ctx, t, server, httpAddress)
	defer entityAdapter.stop()

	automationID := createObservationAutomation(ctx, t, httpAddress, entityAdapter.powerEntityID)
	observationID, err := entityAdapter.publish(ctx)
	if err != nil {
		t.Fatal(err)
	}

	runID := waitForAutomationRun(ctx, t, httpAddress, automationID)
	assertAutomationRunCommandLink(ctx, t, httpAddress, automationID, runID,
		entityAdapter.powerEntityID, string(observationID))
	if count := conditionsHistoryCount(ctx, t, httpAddress, automationID); count != 1 {
		t.Fatalf("trigger report produced %d history entries, want one", count)
	}
	if count := conditionsCommandCount(ctx, t, httpAddress, entityAdapter.powerEntityID); count != 1 {
		t.Fatalf("trigger report produced %d Commands, want one", count)
	}
}
