//go:build integration

package hearthd //nolint:testpackage // Tests exercise package-private assembly and lifecycle behavior.

import (
	"context"
	"fmt"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

//nolint:paralleltest // A full Core and broker are timing-sensitive under concurrent slice tests.
func TestSingleStageSequenceDrivesCommandThroughCore(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 60*time.Second)
	defer cancel()
	server := startLifecycleNATSServer(t)
	httpAddress, stopCore, runErrors := startDeviceFactsCore(
		ctx, t, server.ClientURL(), dbtest.MigratedPath(t),
	)
	defer stopDeviceFactsCore(t, stopCore, runErrors)
	waitForCoreHealthz(ctx, t, httpAddress, runErrors)

	device := startSliceAdapter(ctx, t, server, httpAddress)
	defer device.stop()
	definition := fmt.Sprintf(`{
		"name": "Turn off light after it stays on",
		"enabled": true,
		"triggers": [{"id":"light_on","kind":"sequence","stages":[{"entity_id":%q,
			"comparisons":[{"value_pointer":"","operator":"eq","operand":true}],
			"for_seconds":1}]}],
		"steps": [{"id":"route","kind":"if",
			"conditions":{"id":"sequence-source","kind":"trigger","trigger_ids":["light_on"]},
			"then":[{"kind":"command", "id":"turn_off","entity_id":%q,"operation":"set","parameters":{"value":false}}]}]
	}`, device.powerEntityID, device.powerEntityID)
	automationID := createSequenceSliceAutomation(ctx, t, httpAddress, definition)
	if _, err := device.publish(ctx); err != nil {
		t.Fatal(err)
	}
	run, evidence := waitForSequenceSliceRun(ctx, t, httpAddress, automationID, "light_on", 1)
	assertBranchingTriggerEvidence(t, run, "sequence", []string{"light_on"}, []string{"light_on"})
	if evidence.Deadline != nil {
		t.Fatalf("single stage has deadline %s", evidence.Deadline)
	}
	confirmed := evidence.Stages[0].ConfirmedAt
	if run.StartedAt.Before(confirmed) {
		t.Fatalf("Run started at %s before confirmation %s", run.StartedAt, confirmed)
	}
	for _, execution := range run.Executions {
		if execution.StartedAt.Before(confirmed) {
			t.Fatalf("Step %q started at %s before confirmation %s", execution.StepID, execution.StartedAt, confirmed)
		}
	}
	commandID := requireVerifiedCommandLink(t, run.Executions, "turn_off")
	assertTerminalLinkedCommand(ctx, t, httpAddress, commandID, device.powerEntityID, false)
}
