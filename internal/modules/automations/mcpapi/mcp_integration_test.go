//go:build integration

package mcpapi_test

import (
	"bytes"
	"encoding/json"
	"log/slog"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/mcpapi"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func connectAutomationMCP(t *testing.T, service automationsapi.Automations) *mcp.ClientSession {
	t.Helper()
	return connectAutomationMCPServer(
		t, mcptools.New(mcptools.Config{Name: "hearth", Version: "1.0.0"}), service,
	)
}

func connectAutomationMCPWithLogs(
	t *testing.T,
	service automationsapi.Automations,
	logs *bytes.Buffer,
) *mcp.ClientSession {
	t.Helper()
	return connectAutomationMCPServer(t, mcptools.New(mcptools.Config{
		Name: "hearth", Version: "1.0.0", Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	}), service)
}

func connectAutomationMCPServer(
	t *testing.T,
	server *mcptools.Server,
	service automationsapi.Automations,
) *mcp.ClientSession {
	t.Helper()
	automationsapi.Register(server, service)
	httpServer := httptest.NewServer(server.HTTPHandler())
	t.Cleanup(httpServer.Close)
	session, err := mcp.NewClient(
		&mcp.Implementation{Name: "hearth-automations-test", Version: "1.0.0"},
		nil,
	).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: httpServer.URL}, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	t.Cleanup(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Errorf("close MCP session: %v", closeErr)
		}
	})
	return session
}

// TestAutomationMCPDefinitionLifecycle proves create, list, get, replace, and
// delete call the Automations service over a live MCP session.
func TestAutomationMCPDefinitionLifecycle(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)

	definition := definitionArguments(t, definitionDocument(t, 2))
	created := decodeStructuredInto[AutomationReceiptRead](t, callAutomationTool(
		t, session, "create_automation",
		map[string]any{"definition": definition},
	))
	if !strings.HasPrefix(created.ID, "aut_") || created.Revision != 1 {
		t.Fatalf("created automation = %#v", created)
	}

	read := exactToolBody(t, callAutomationTool(
		t, session, "get_automation", map[string]any{"automation_id": created.ID},
	))
	definition["name"] = "Office light"
	if read["automation_id"] != created.ID || read["revision"] != json.Number("1") ||
		canonicalJSON(t, read["definition"]) != canonicalJSON(t, definition) {
		t.Fatalf("get_automation = %v, want %v with definition %v", read, created, definition)
	}

	page := decodeStructuredInto[AutomationCollectionRead](t, callAutomationTool(
		t, session, "list_automations", map[string]any{"limit": 1},
	))
	if len(page.Items) != 1 || page.Items[0].ID != created.ID {
		t.Fatalf("list_automations = %#v", page)
	}

	replaced := decodeStructuredInto[AutomationReceiptRead](t, callAutomationTool(
		t, session, "replace_automation", map[string]any{
			"automation_id":     created.ID,
			"expected_revision": created.Revision,
			"definition":        definitionArguments(t, definitionDocument(t, 1)),
		},
	))
	if replaced.Revision != 2 {
		t.Fatalf("replace_automation = %#v", replaced)
	}

	deleted := exactToolBody(t, callAutomationTool(t, session, "delete_automation", map[string]any{
		"automation_id":     created.ID,
		"expected_revision": replaced.Revision,
	}))
	if _, present := deleted["revision"]; present || deleted["deleted"] != true ||
		deleted["automation_id"] != created.ID || deleted["deleted_revision"] != json.Number("2") {
		t.Fatalf("delete_automation = %#v", deleted)
	}

	missing := callAutomationTool(t, session, "get_automation", map[string]any{"automation_id": created.ID})
	if text := toolErrorText(t, missing); !strings.Contains(text, "not_found") {
		t.Fatalf("read-after-delete error = %q, want not_found", text)
	}
}

// TestAutomationMCPManualRunAndHistory proves a manual Run admitted over MCP is
// readable through the history tool and the history entry tool.
func TestAutomationMCPManualRunAndHistory(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)

	created := decodeStructuredInto[AutomationReceiptRead](t, callAutomationTool(
		t, session, "create_automation",
		map[string]any{"definition": definitionArguments(t, definitionDocument(t, 1))},
	))

	run := decodeStructuredInto[RunReceiptRead](t, callAutomationTool(
		t, session, "start_automation_run", map[string]any{"automation_id": created.ID},
	))
	if run.AutomationID != created.ID || run.Status != "running" {
		t.Fatalf("start_automation_run = %#v", run)
	}
	waitForAPI(t, service, created.ID, run.ID)

	history := decodeStructuredInto[AutomationHistoryCollectionRead](t, callAutomationTool(
		t, session, "list_automation_history", map[string]any{"automation_id": created.ID, "limit": 1},
	))
	if len(history.Items) != 1 || history.Items[0].ID != run.ID || history.Items[0].Status != "succeeded" {
		t.Fatalf("list_automation_history = %#v", history)
	}

	entry := decodeStructuredInto[HistoryDetailRead](t, callAutomationTool(
		t, session, "get_automation_history_entry",
		map[string]any{"automation_id": created.ID, "entry_id": run.ID},
	))
	if entry.ID != run.ID || entry.AutomationID != created.ID || entry.Kind != "run" || entry.Status != "succeeded" ||
		entry.Cause.Kind != "manual" ||
		len(entry.Executions) != 1 {
		t.Fatalf("get_automation_history_entry = %#v", entry)
	}
}

// TestAutomationMCPManualConditionBlockRetainsReadableSkip proves one committed
// manual Skip crosses MCP twice: as a structured failure carrying its history
// reference, and as the history entry and history summary bodies the tools'
// output schemas describe.
func TestAutomationMCPManualConditionBlockRetainsReadableSkip(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	service := newAutomationService(t, stub)
	session := connectAutomationMCP(t, service)
	conditionEntity, err := devices.NewEntityID()
	if err != nil {
		t.Fatal(err)
	}
	created := decodeStructuredInto[AutomationReceiptRead](t, callAutomationTool(
		t, session, "create_automation", map[string]any{
			"definition": definitionArguments(t, conditionalDefinitionDocument(t, conditionEntity)),
		},
	))
	stub.setEntityStateSnapshot(apiStateSnapshot(t, conditionEntity, `{"mode":"blocked"}`))

	blocked := callAutomationTool(t, session, "start_automation_run",
		map[string]any{"automation_id": created.ID})
	_ = toolErrorText(t, blocked)
	failure := decodeStructuredInto[struct {
		FailureCode string `json:"failure_code"`
		HistoryURL  string `json:"history_url"`
		HistoryID   string `json:"history_id"`
	}](t, blocked)
	if failure.FailureCode != "conditions_false" || failure.HistoryID == "" ||
		failure.HistoryURL != "/v1/automations/"+created.ID+"/history/"+failure.HistoryID {
		t.Fatalf("blocked manual run failure = %#v", failure)
	}

	entry := decodeStructuredInto[HistoryDetailRead](t, callAutomationTool(
		t, session, "get_automation_history_entry",
		map[string]any{"automation_id": created.ID, "entry_id": failure.HistoryID},
	))
	if entry.ID != failure.HistoryID || entry.Kind != "skip" || entry.Reason != "conditions_false" {
		t.Fatalf("history entry = %#v", entry)
	}
	decision := entry.ConditionDecision
	if decision.Evaluation == nil || decision.Evaluation.Result != "false" || decision.Mode != "evaluated" {
		t.Fatalf("skip decision = %#v", decision)
	}

	history := decodeStructuredInto[AutomationHistoryCollectionRead](t, callAutomationTool(
		t, session, "list_automation_history", map[string]any{"automation_id": created.ID},
	))
	if len(history.Items) != 1 || history.Items[0].ID != failure.HistoryID || history.Items[0].Kind != "skip" {
		t.Fatalf("history = %#v", history)
	}
	if history.Items[0].Reason != "conditions_false" || history.Items[0].Status != "" {
		t.Fatalf("skip summary = %#v", history.Items[0])
	}
}

// TestAutomationMCPFailuresPreserveStableCodes proves domain failures cross as
// isError tool results carrying the stable problem code, and that a missing
// Automation and a missing history entry publish distinct not-found codes an
// agent can branch on.
func TestAutomationMCPFailuresPreserveStableCodes(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)

	created := decodeStructuredInto[AutomationReceiptRead](t, callAutomationTool(
		t, session, "create_automation",
		map[string]any{"definition": definitionArguments(t, definitionDocument(t, 1))},
	))
	run := decodeStructuredInto[RunReceiptRead](t, callAutomationTool(
		t, session, "start_automation_run", map[string]any{"automation_id": created.ID},
	))
	waitForAPI(t, service, created.ID, run.ID)
	unknown, err := automations.NewAutomationID()
	if err != nil {
		t.Fatal(err)
	}
	unknownEntry, err := automations.NewRunID()
	if err != nil {
		t.Fatal(err)
	}
	cases := []struct {
		name      string
		tool      string
		arguments map[string]any
		code      string
	}{
		{
			"get_automation with an unknown Automation",
			"get_automation",
			map[string]any{"automation_id": string(unknown)},
			"automation_not_found",
		},
		{
			"replace_automation with an unknown Automation",
			"replace_automation",
			map[string]any{
				"automation_id":     string(unknown),
				"expected_revision": 1,
				"definition":        definitionArguments(t, definitionDocument(t, 1)),
			},
			"automation_not_found",
		},
		{
			"delete_automation with an unknown Automation",
			"delete_automation",
			map[string]any{"automation_id": string(unknown), "expected_revision": 1},
			"automation_not_found",
		},
		{
			"start_automation_run with an unknown Automation",
			"start_automation_run",
			map[string]any{"automation_id": string(unknown)},
			"automation_not_found",
		},
		{
			"get_automation_history_entry with an unknown entry",
			"get_automation_history_entry",
			map[string]any{"automation_id": created.ID, "entry_id": string(unknownEntry)},
			"automation_history_entry_not_found",
		},
		{
			"get_automation_history_entry with an unknown Automation",
			"get_automation_history_entry",
			map[string]any{"automation_id": string(unknown), "entry_id": run.ID},
			"automation_history_entry_not_found",
		},
		{
			"replace_automation with a stale revision",
			"replace_automation",
			map[string]any{
				"automation_id":     created.ID,
				"expected_revision": 99,
				"definition":        definitionArguments(t, definitionDocument(t, 1)),
			},
			"revision_conflict",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			result := callAutomationTool(t, session, test.tool, test.arguments)
			fields := decodeStructuredInto[struct {
				FailureCode string `json:"failure_code"`
				Message     string `json:"message"`
			}](t, result)
			if fields.FailureCode != test.code {
				t.Fatalf("%s failure_code = %q, want %q", test.tool, fields.FailureCode, test.code)
			}
			_ = toolErrorText(t, result)
		})
	}
}
