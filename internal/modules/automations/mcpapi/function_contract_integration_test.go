//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"testing"
)

func TestFunctionMCPDelayRunHasOnlyDelayExecution(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)
	document := delayDocument(`{"id":"wait","kind":"delay","duration_ms":1}`)
	created := exactToolBody(
		t,
		callAutomationTool(t, session, "create_automation", json.RawMessage(`{"definition":`+document+`}`)),
	)
	id := created["automation_id"].(string)
	started := exactToolBody(
		t,
		callAutomationTool(t, session, "start_automation_run", map[string]any{"automation_id": id}),
	)
	runID := started["run_id"].(string)
	waitForAPI(t, service, id, runID)
	run := exactToolBody(
		t,
		callAutomationTool(
			t,
			session,
			"get_automation_history_entry",
			map[string]any{"automation_id": id, "entry_id": runID},
		),
	)
	if run["status"] != "succeeded" || len(run["executions"].([]any)) != 1 ||
		run["executions"].([]any)[0].(map[string]any)["kind"] != "delay" {
		t.Fatalf("Delay Run lacks its native execution: %v", run)
	}
}
