package mcpapi //nolint:testpackage // Exercise the history result against the MCP-only schema.

import (
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi/mcptest"
)

func TestListAutomationHistoryKeepsPlainMCPContract(t *testing.T) {
	t.Parallel()
	const id = "aut_01980000-0000-7000-8000-000000000001"
	service := &invocationSummaryService{summary: automations.HistorySummary{
		ID: "run", AutomationID: id, AutomationName: "Lights", Revision: 2,
		RecordedAt: time.Date(2026, 12, 1, 10, 0, 0, 0, time.UTC),
		Cause:      automations.ManualCause{}, Body: automations.RunHistorySummary{Status: automations.RunFailed},
		ConditionSummary: automations.BypassedSummary{},
	}}
	server := mcptools.New(mcptools.Config{Name: "history", Version: "1"})
	Register(server, service)
	session := mcptest.Connect(t, server)
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "list_automation_history", Arguments: map[string]any{"automation_id": id, "limit": 1},
	})
	if err != nil || result.IsError {
		t.Fatalf("list history: %v, %v", result, err)
	}
	item := map[string]any{
		"entry_id": "run", "automation_id": id, "kind": "run", "revision": json.Number("2"),
		"recorded_at": "2026-12-01T10:00:00Z", "source": "manual", "status": "failed",
	}
	want := map[string]any{"items": []any{item}}
	if !reflect.DeepEqual(result.StructuredContent, want) {
		t.Fatalf("MCP history = %#v, want %#v", result.StructuredContent, want)
	}
	schema := compileResultContract(t, "historySummaries", "")
	if err = schema.Validate(result.StructuredContent); err != nil {
		t.Fatal(err)
	}
	item["context"] = "command_failed"
	if schema.Validate(want) == nil {
		t.Fatal("MCP summary accepts HTTP Activity context")
	}
	delete(item, "context")
	want["counts"] = map[string]any{"all": 1, "problems": 1, "skipped": 0, "completed": 0, "running": 0}
	if schema.Validate(want) == nil {
		t.Fatal("MCP page accepts HTTP Activity counts")
	}
}
