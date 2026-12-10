//go:build integration

package hearthd //nolint:testpackage // Reuses package-private assembly stubs.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/jsonrpc"
	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesmcp "github.com/mholtzscher/hearth/internal/modules/devices/mcpapi"
	"github.com/mholtzscher/hearth/internal/modules/household"
)

// mcpCatalogToolNames is the full fixed Core tool catalog, including Function
// discovery and invocation even before any Adapter registers a catalog.
func mcpCatalogToolNames() []string {
	return []string{
		"list_entities",
		"get_entity",
		"update_entity",
		"execute_entity_command",
		"list_entity_commands",
		"list_devices",
		"get_device",
		"update_device",
		"list_labels",
		"create_label",
		"rename_label",
		"delete_label",
		"get_command",
		"list_commands",
		"list_adapters",
		"get_adapter",
		"retire_adapter",
		"list_adapter_health_history",
		"list_adapter_functions",
		"get_adapter_function",
		"invoke_adapter_function",
		"list_adapter_function_invocations",
		"get_adapter_function_invocation",
		"list_entity_availability_history",
		"list_entity_state_history",
		"query_entity_state_history",
		"present_automation",
		"list_entity_events",
		"create_automation",
		"list_automations",
		"get_automation",
		"replace_automation",
		"delete_automation",
		"start_automation_run",
		"list_automation_history",
		"get_automation_history_entry",
		"preview_automation_trigger",
		"propose_automation_trigger",
		"list_notification_destinations",
		"get_notification_destination",
		"send_notification",
		"list_notifications",
		"get_notification",
	}
}

func connectAssembledMCP(t *testing.T, handler http.Handler) *mcp.ClientSession {
	t.Helper()
	httpServer := httptest.NewServer(handler)
	t.Cleanup(httpServer.Close)
	session, err := mcp.NewClient(
		&mcp.Implementation{Name: "hearth-hearthd-test", Version: "1.0.0"},
		nil,
	).Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: httpServer.URL + "/mcp"}, nil)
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

func mcpCallTool(t *testing.T, session *mcp.ClientSession, name string, arguments map[string]any) *mcp.CallToolResult {
	t.Helper()
	result, err := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if result == nil {
		t.Fatalf("call %s returned no result", name)
	}
	return result
}

func mcpStructuredFields(t *testing.T, result *mcp.CallToolResult) map[string]any {
	t.Helper()
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	fields := make(map[string]any)
	if unmarshalErr := json.Unmarshal(raw, &fields); unmarshalErr != nil {
		t.Fatalf("unmarshal structured content %s: %v", raw, unmarshalErr)
	}
	return fields
}

func mcpErrorText(t *testing.T, result *mcp.CallToolResult) string {
	t.Helper()
	if !result.IsError {
		t.Fatalf("result = %#v, want an isError tool result", result)
	}
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok {
			return text.Text
		}
	}
	t.Fatalf("error result has no text content: %#v", result.Content)
	return ""
}

func decodeMCPLogRecord(t *testing.T, raw []byte) map[string]any {
	t.Helper()
	line, _, _ := bytes.Cut(bytes.TrimSpace(raw), []byte("\n"))
	if len(line) == 0 {
		t.Fatal("no log record was written")
	}
	var record map[string]any
	if err := json.Unmarshal(line, &record); err != nil {
		t.Fatalf("decode log record %s: %v", line, err)
	}
	return record
}

// TestMCPInternalFailureLogsToTheInjectedLogger proves assembly routes MCP
// diagnostics to the application logger it was given: the injected logger
// receives one safe record and the raw cause never reaches it.
//
// This test mutates the global logger, so it deliberately does not run in
// parallel.
//
//nolint:paralleltest // Mutates the process-wide default logger to prove isolation.
func TestMCPInternalFailureLogsToTheInjectedLogger(t *testing.T) {
	const sentinel = "SENTINEL-mcp-secret-DEADBEEF"
	var injected, global bytes.Buffer
	previous := slog.Default()
	slog.SetDefault(slog.New(slog.NewJSONHandler(&global, nil)))
	t.Cleanup(func() { slog.SetDefault(previous) })

	stub := &stubDevices{executeCommand: func(
		context.Context,
		devices.CommandInput,
	) (devices.CommandResult, error) {
		return devices.CommandResult{}, errors.New("upstream rejected: " + sentinel)
	}}
	injectedLogger := slog.New(slog.NewJSONHandler(&injected, nil))
	handler, _ := newHTTPHandler(
		nil,
		stub,
		&stubAutomations{},
		&stubNotifications{},
		stub,
		&stubFunctions{},
		&stubAgent{},
		&testReadiness{},
		stub,
		&stubAutomations{},
		&stubFunctions{},
		newMCPServer(
			stub,
			&stubAutomations{},
			&stubNotifications{},
			stub,
			&stubFunctions{},
			injectedLogger,
			testDevicesPresenter(),
		),
		nil,
		household.Settings{},
	)
	session := connectAssembledMCP(t, handler)

	result := mcpCallTool(t, session, "execute_entity_command", map[string]any{
		"entity_id": string(testHTTPEntityID), "operation": "set", "parameters": map[string]any{"value": true},
	})
	if text := mcpErrorText(t, result); text != `{"failure_code":"internal_error","message":"internal error"}` {
		t.Fatalf("error text = %q, want the generic internal failure", text)
	}
	if global.Len() != 0 {
		t.Fatalf("global default logger received %s, want none", global.Bytes())
	}
	if strings.Contains(injected.String(), sentinel) || strings.Contains(global.String(), sentinel) {
		t.Fatalf("logs leaked the cause: injected=%s global=%s", injected.Bytes(), global.Bytes())
	}
	record := decodeMCPLogRecord(t, injected.Bytes())
	if record["level"] != "ERROR" || record["event"] != "mcp.tool_internal_failure" ||
		record["tool"] != "execute_entity_command" || record["error_code"] != "internal_error" {
		t.Fatalf("log record = %#v", record)
	}
	if errorType, _ := record["error_type"].(string); errorType == "" {
		t.Fatalf("log error_type = %#v, want a non-empty Go error type name", record["error_type"])
	}
	if _, ok := record["error"]; ok {
		t.Fatalf("log record = %#v, want no raw error field", record)
	}
}

// TestMCPEndpointExposesTheFullCatalog proves the assembled Core HTTP handler
// mounts /mcp on the same listener and registers the whole household catalog, so
// assembly cannot silently drop a module's tools.
func TestMCPEndpointExposesTheFullCatalog(t *testing.T) {
	t.Parallel()
	handler, _ := newHTTPHandler(
		nil,
		&stubDevices{},
		&stubAutomations{},
		&stubNotifications{},
		&stubDevices{},
		&stubFunctions{},
		&stubAgent{},
		&testReadiness{},
		&stubDevices{},
		&stubAutomations{},
		&stubFunctions{},
		newMCPServer(
			&stubDevices{},
			&stubAutomations{},
			&stubNotifications{},
			&stubDevices{},
			&stubFunctions{},
			nil,
			testDevicesPresenter(),
		),
		nil, household.Settings{},
	)
	session := connectAssembledMCP(t, handler)

	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	if len(listed.Tools) != len(mcpCatalogToolNames()) {
		t.Fatalf("tools = %d, want %d", len(listed.Tools), len(mcpCatalogToolNames()))
	}
	registered := make(map[string]*mcp.Tool, len(listed.Tools))
	for _, tool := range listed.Tools {
		registered[tool.Name] = tool
	}
	for _, name := range []string{"present_view", "compose_view"} {
		if registered[name] != nil {
			t.Errorf("external MCP advertised Agent view tool %s", name)
		}
		_, callErr := session.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: map[string]any{}})
		protocolError, ok := errors.AsType[*jsonrpc.Error](callErr)
		if !ok || protocolError.Code != jsonrpc.CodeInvalidParams ||
			!strings.Contains(protocolError.Message, "unknown tool") {
			t.Errorf("external MCP call to %s: %v, want unknown tool", name, callErr)
		}
	}
	for _, name := range mcpCatalogToolNames() {
		tool, ok := registered[name]
		if !ok {
			t.Errorf("catalog is missing tool %q", name)
			continue
		}
		if tool.Description == "" {
			t.Errorf("tool %q has no description", name)
		}
		if tool.InputSchema == nil {
			t.Errorf("tool %q has no input schema", name)
		}
		if tool.OutputSchema != nil {
			t.Errorf("tool %q advertises an output schema", name)
		}
	}
	assertToolsOnlyMCPDiscovery(t, handler, session)
	assertMCPWireOmitsOutputSchemas(t, handler)
}

func assertMCPWireOmitsOutputSchemas(t *testing.T, handler http.Handler) {
	t.Helper()
	request := httptest.NewRequest(
		http.MethodPost,
		"/mcp",
		strings.NewReader(`{"jsonrpc":"2.0","id":2,"method":"tools/list","params":{}}`),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	_, data, found := strings.Cut(response.Body.String(), "data: ")
	if response.Code != http.StatusOK || !found {
		t.Fatalf("tools/list = %d: %s", response.Code, response.Body.String())
	}
	var envelope struct {
		Result struct {
			Tools []map[string]json.RawMessage `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Result.Tools) != len(mcpCatalogToolNames()) {
		t.Fatalf("wire catalog has %d tools", len(envelope.Result.Tools))
	}
	for _, tool := range envelope.Result.Tools {
		if _, present := tool["outputSchema"]; present {
			t.Fatalf("wire tool advertises outputSchema: %s", tool["name"])
		}
		if len(tool["inputSchema"]) == 0 {
			t.Fatalf("wire tool omits inputSchema: %s", tool["name"])
		}
	}
}

func assertToolsOnlyMCPDiscovery(t *testing.T, handler http.Handler, session *mcp.ClientSession) {
	t.Helper()
	// Inspect the raw initialize response so absence is a wire assertion, not
	// merely a nil SDK field after decoding.
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2026-07-28","capabilities":{},"clientInfo":{"name":"discovery-test","version":"1.0.0"}}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	_, data, found := strings.Cut(response.Body.String(), "data: ")
	if !found {
		t.Fatalf("initialize has no SSE data: %s", response.Body.String())
	}
	var initialized struct {
		Result struct {
			Capabilities map[string]json.RawMessage `json:"capabilities"`
			ServerInfo   mcp.Implementation         `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(strings.TrimSpace(data)), &initialized); err != nil {
		t.Fatalf("initialize response = %s: %v", response.Body.String(), err)
	}
	if response.Code != http.StatusOK || initialized.Result.ServerInfo.Name != mcpName ||
		initialized.Result.ServerInfo.Version != "1.0.0" {
		t.Fatalf("initialize = %d: %s", response.Code, response.Body.String())
	}
	if _, exists := initialized.Result.Capabilities["resources"]; exists {
		t.Fatalf("initialize advertises resources: %s", response.Body.String())
	}
	if _, exists := initialized.Result.Capabilities["tools"]; !exists {
		t.Fatalf("initialize omits tools: %s", response.Body.String())
	}
	resources, err := session.ListResources(t.Context(), nil)
	if err != nil || len(resources.Resources) != 0 {
		t.Fatalf("resources = %+v, error = %v", resources, err)
	}
	templates, err := session.ListResourceTemplates(t.Context(), nil)
	if err != nil || len(templates.ResourceTemplates) != 0 {
		t.Fatalf("resource templates = %+v, error = %v", templates, err)
	}
	if result, readErr := session.ReadResource(
		t.Context(),
		&mcp.ReadResourceParams{URI: "hearth://entities"},
	); readErr == nil {
		t.Fatalf("old resource URI resolved: %+v", result)
	}
}

// TestMCPEndpointReturnsTypedStructuredOutput proves a successful tool call over
// the assembled endpoint still returns the typed body as structured content.
func TestMCPEndpointReturnsTypedStructuredOutput(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) {
		return devices.EntityWithState{Entity: devices.Entity{
			ID: testHTTPEntityID, DeviceID: testHTTPDeviceID, AdapterID: "simulator", Name: "Power",
			TypeID: devices.EntityTypePowerV1, Support: devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
		}}, nil
	}}
	handler, _ := newHTTPHandler(
		nil,
		stub,
		&stubAutomations{},
		&stubNotifications{},
		stub,
		&stubFunctions{},
		&stubAgent{},
		&testReadiness{},
		stub,
		&stubAutomations{},
		&stubFunctions{},
		newMCPServer(
			stub,
			&stubAutomations{},
			&stubNotifications{},
			stub,
			&stubFunctions{},
			nil,
			testDevicesPresenter(),
		),
		nil,
		household.Settings{},
	)
	session := connectAssembledMCP(t, handler)

	result := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": string(testHTTPEntityID)})
	if result.IsError {
		t.Fatalf("result = %#v, want a successful tool result", result)
	}
	var body devicesmcp.EntityDetail
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if unmarshalErr := json.Unmarshal(raw, &body); unmarshalErr != nil {
		t.Fatalf("unmarshal structured content %s: %v", raw, unmarshalErr)
	}
	if body.EntityID != string(testHTTPEntityID) || body.Name != "Power" {
		t.Fatalf("entity detail = %#v, want the independent MCP projection", body)
	}
}

// TestMCPEndpointMapsToolErrorToStructuredFailure proves a domain ToolError
// crosses the assembled endpoint as an isError result carrying both the stable
// human text and the machine-readable failure_code and Command status.
func TestMCPEndpointMapsToolErrorToStructuredFailure(t *testing.T) {
	t.Parallel()
	const commandID = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab")
	stub := &stubDevices{executeCommand: func(
		context.Context,
		devices.CommandInput,
	) (devices.CommandResult, error) {
		return devices.CommandResult{}, &devices.CommandExecutionError{
			CommandID: commandID, Err: devices.ErrEntityDisabled,
		}
	}}
	handler, _ := newHTTPHandler(
		nil,
		stub,
		&stubAutomations{},
		&stubNotifications{},
		stub,
		&stubFunctions{},
		&stubAgent{},
		&testReadiness{},
		stub,
		&stubAutomations{},
		&stubFunctions{},
		newMCPServer(
			stub,
			&stubAutomations{},
			&stubNotifications{},
			stub,
			&stubFunctions{},
			nil,
			testDevicesPresenter(),
		),
		nil,
		household.Settings{},
	)
	session := connectAssembledMCP(t, handler)

	result := mcpCallTool(t, session, "execute_entity_command", map[string]any{
		"entity_id": string(testHTTPEntityID), "operation": "set", "parameters": map[string]any{"value": true},
	})
	text := mcpErrorText(t, result)
	if !strings.Contains(text, `"failure_code":"entity_disabled"`) {
		t.Fatalf("error text = %q, want the stable failure text", text)
	}
	fields := mcpStructuredFields(t, result)
	if fields["failure_code"] != "entity_disabled" {
		t.Fatalf("failure_code = %#v, want entity_disabled", fields["failure_code"])
	}
	if fields["status"] != string(devices.CommandStatusEntityDisabled) {
		t.Fatalf("status = %#v, want the durable Command status", fields["status"])
	}
	if fields["command_id"] != string(commandID) {
		t.Fatalf("command_id = %#v, want the durable Command ID", fields["command_id"])
	}
}

// TestMCPEndpointRejectsInvalidInputBeforeTheHandler proves the shared pipeline
// returns a structured failure and never reaches the service for invalid input.
func TestMCPEndpointRejectsInvalidInputBeforeTheHandler(t *testing.T) {
	t.Parallel()
	// stubDevices panics on any ExecuteCommand call, so a handler that ran for
	// invalid input fails the test instead of reaching the service.
	handler, _ := newHTTPHandler(
		nil,
		&stubDevices{},
		&stubAutomations{},
		&stubNotifications{},
		&stubDevices{},
		&stubFunctions{},
		&stubAgent{},
		&testReadiness{},
		&stubDevices{},
		&stubAutomations{},
		&stubFunctions{},
		newMCPServer(
			&stubDevices{},
			&stubAutomations{},
			&stubNotifications{},
			&stubDevices{},
			&stubFunctions{},
			nil,
			testDevicesPresenter(),
		),
		nil, household.Settings{},
	)
	session := connectAssembledMCP(t, handler)

	result := mcpCallTool(t, session, "execute_entity_command", map[string]any{
		"entity_id": string(testHTTPEntityID), "parameters": map[string]any{"value": true},
	})
	if text := mcpErrorText(t, result); text == "" {
		t.Fatal("invalid input error text is empty")
	}
	if fields := mcpStructuredFields(t, result); fields["failure_code"] != "invalid_arguments" {
		t.Fatalf("structured content = %#v, want invalid_arguments", fields)
	}
}

func TestMCPCatalogServersKeepTheirOwnServices(t *testing.T) {
	t.Parallel()
	for _, name := range []string{"First server", "Second server"} {
		var reads atomic.Int32
		stub := &stubDevices{getEntity: func(_ context.Context, id devices.EntityID) (devices.EntityWithState, error) {
			if id != testHTTPEntityID {
				return devices.EntityWithState{}, errors.New("invalid ID reached service")
			}
			reads.Add(1)
			return devices.EntityWithState{
				Entity: devices.Entity{
					ID:        id,
					DeviceID:  testHTTPDeviceID,
					AdapterID: "simulator",
					Name:      name,
					TypeID:    devices.EntityTypePowerV1,
					Support:   devices.EntitySupport(`{"state":{},"operations":{"set":{}}}`),
				},
			}, nil
		}}
		handler, _ := newHTTPHandler(
			nil,
			stub,
			&stubAutomations{},
			&stubNotifications{},
			stub,
			&stubFunctions{},
			&stubAgent{},
			&testReadiness{},
			stub,
			&stubAutomations{},
			&stubFunctions{},
			newMCPServer(
				stub,
				&stubAutomations{},
				&stubNotifications{},
				stub,
				&stubFunctions{},
				nil,
				testDevicesPresenter(),
			),
			nil,
			household.Settings{},
		)
		session := connectAssembledMCP(t, handler)
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			for range 4 {
				result := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": string(testHTTPEntityID)})
				if result.IsError || mcpStructuredFields(t, result)["name"] != name {
					t.Fatalf("server isolation failed: %+v", result)
				}
				rejected := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": nil})
				if !rejected.IsError || mcpStructuredFields(t, rejected)["failure_code"] != "invalid_entity_id" {
					t.Fatalf("invalid input = %+v", rejected)
				}
			}
			if reads.Load() != 4 {
				t.Fatalf("service reads = %d, want 4", reads.Load())
			}
		})
	}
}
