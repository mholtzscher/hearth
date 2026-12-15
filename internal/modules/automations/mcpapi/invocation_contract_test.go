package mcpapi //nolint:testpackage // Verify the MCP result projection against its published schema.

import (
	"context"
	"encoding/json"
	"reflect"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi/mcptest"
)

type invocationSummaryService struct {
	Automations

	summary automations.HistorySummary
}

func (s *invocationSummaryService) ListHistory(
	context.Context, automations.ListHistoryParams,
) (automations.HistoryPage, error) {
	return automations.HistoryPage{
		Page: automations.Page[automations.HistorySummary]{Items: []automations.HistorySummary{s.summary}},
	}, nil
}

//nolint:gocognit // Each lifecycle projection checks its public fields and schema together.
func TestInvocationMCPHistoryResultsMatchContracts(t *testing.T) {
	t.Parallel()
	const target = "aut_01980000-0000-7000-8000-000000000002"
	const parent = "aut_01980000-0000-7000-8000-000000000003"
	const parentRun = "arn_01980000-0000-7000-8000-000000000004"
	const childRun = "arn_01980000-0000-7000-8000-000000000005"
	const nestedRun = "arn_01980000-0000-7000-8000-000000000006"
	const definition = `{"name":"Reusable","enabled":false,"triggers":[],"steps":[{"id":"call","kind":"sub_automation","automation_id":"` + target + `"}]}`
	snapshot, decodeErr := automations.DecodeDefinition([]byte(definition))
	if decodeErr != nil {
		t.Fatal(decodeErr)
	}
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	cause := automations.InvocationCause{ParentAutomationID: parent, ParentRunID: parentRun, ParentStepID: "call"}
	for _, test := range []struct {
		name     string
		state    automations.SubAutomationExecutionState
		phase    string
		evidence map[string]any
	}{
		{"running", automations.SubAutomationRunning{ChildRunID: nestedRun}, "running",
			map[string]any{"child_run_id": nestedRun}},
		{"succeeded", automations.SubAutomationSucceeded{ChildRunID: nestedRun, CompletedAt: at}, "succeeded",
			map[string]any{"child_run_id": nestedRun}},
		{"rejected", automations.SubAutomationRejected{CompletedAt: at, ReasonCode: "automation_busy"}, "failed",
			map[string]any{"reason_code": "automation_busy"}},
		{"child failed", automations.SubAutomationChildFailed{ChildRunID: nestedRun, CompletedAt: at, Outcome: automations.FailedRun{FailureCode: "executor_fault"}}, "failed",
			map[string]any{"child_run_id": nestedRun, "child_status": "failed", "reason_code": "automation_run_failed", "child_failure_code": "executor_fault"}},
		{"interrupted", automations.SubAutomationInterrupted{ChildRunID: nestedRun, CompletedAt: at, ReasonCode: "core_stopping"}, "interrupted",
			map[string]any{"child_run_id": nestedRun, "reason_code": "core_stopping"}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			run := automations.NewRunSnapshot(
				automations.Record{ID: target, Revision: 1, Definition: snapshot},
				childRun,
				cause,
				nil,
				automations.NotConfiguredDecision(),
				at,
			)
			run.ValueInitialization = &automations.RunValueInitialization{
				RecordedAt: at,
				Body:       automations.ValuesInitialized{Values: json.RawMessage(`{}`)},
			}
			run.Executions = []automations.StepExecution{
				{
					StepID:   "call",
					Sequence: 0,
					Details:  automations.SubAutomationExecutionDetails{StartedAt: at, State: test.state},
				},
			}
			detail, err := runDetail(run)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(detail)
			if err != nil {
				t.Fatal(err)
			}
			var doc map[string]any
			if err = json.Unmarshal(raw, &doc); err != nil {
				t.Fatal(err)
			}
			wantCause := map[string]any{
				"kind":                 "invocation",
				"parent_automation_id": parent,
				"parent_run_id":        parentRun,
				"parent_step_id":       "call",
			}
			if !reflect.DeepEqual(doc["cause"], wantCause) ||
				!reflect.DeepEqual(doc["snapshot"].(map[string]any)["triggers"], []any{}) {
				t.Fatalf("invocation cause or triggers: %s", raw)
			}
			executions := doc["executions"].([]any)
			if len(executions) != 1 {
				t.Fatalf("executions = %v", executions)
			}
			step := executions[0].(map[string]any)
			if step["phase"] != test.phase || !reflect.DeepEqual(step["evidence"], test.evidence) {
				t.Fatalf("execution = %v, want %s with %v", step, test.phase, test.evidence)
			}
			if err = compileResultContract(t, "historyDetail", "").Validate(doc); err != nil {
				t.Fatalf("published contract: %v", err)
			}
		})
	}
}

func TestInvocationMCPSummaryMatchesContract(t *testing.T) {
	t.Parallel()
	const target = "aut_01980000-0000-7000-8000-000000000002"
	const childRun = "arn_01980000-0000-7000-8000-000000000005"
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	cause := automations.InvocationCause{
		ParentAutomationID: "aut_01980000-0000-7000-8000-000000000003",
		ParentRunID:        "arn_01980000-0000-7000-8000-000000000004", ParentStepID: "call",
	}
	service := &invocationSummaryService{summary: automations.HistorySummary{
		ID: childRun, AutomationID: target, Revision: 1, RecordedAt: at, Cause: cause,
		Body: automations.RunHistorySummary{Status: automations.RunRunning},
	}}
	server := mcptools.New(mcptools.Config{Name: "invocation", Version: "1"})
	Register(server, service)
	session := mcptest.Connect(t, server)
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{
		Name: "list_automation_history", Arguments: map[string]any{"automation_id": target},
	})
	if err != nil || result.IsError {
		t.Fatalf("list_automation_history: result=%v err=%v", result, err)
	}
	doc := result.StructuredContent.(map[string]any)
	if err = compileResultContract(t, "historySummaries", "").Validate(doc); err != nil {
		t.Fatalf("summary schema: %v", err)
	}
	items := doc["items"].([]any)
	if len(items) != 1 {
		t.Fatalf("summaries = %v", items)
	}
	item := items[0].(map[string]any)
	if item["entry_id"] != childRun || item["automation_id"] != target || item["kind"] != "run" ||
		item["source"] != "invocation" || item["status"] != "running" {
		t.Fatalf("invocation summary = %v", item)
	}
}
