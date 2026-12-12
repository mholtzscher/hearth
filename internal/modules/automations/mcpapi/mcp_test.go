package mcpapi_test

import (
	"bytes"
	"encoding/json"
	"errors"
	"log/slog"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/mcpapi"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi/mcptest"
)

func connectRecordingMCP(t *testing.T, service automationsapi.Automations, logger *slog.Logger) *mcp.ClientSession {
	t.Helper()
	server := mcptools.New(mcptools.Config{Name: "hearth", Version: "1.0.0", Logger: logger})
	automationsapi.Register(server, service)
	return mcptest.Connect(t, server)
}

// TestAutomationMCPExposesExactToolNames proves the spec tool names list
// over the official client.
func TestAutomationMCPExposesExactToolNames(t *testing.T) {
	t.Parallel()
	session := connectRecordingMCP(t, newRecordingAutomations(), nil)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	names := make(map[string]bool, len(tools.Tools))
	for _, tool := range tools.Tools {
		names[tool.Name] = true
	}
	want := []string{
		"present_automation",
		"create_automation",
		"list_automations",
		"get_automation",
		"replace_automation",
		"delete_automation",
		"start_automation_run",
		"list_automation_history",
		"get_automation_history_entry",
	}
	for _, name := range want {
		if !names[name] {
			t.Fatalf("tool %q is not registered: %#v", name, names)
		}
		delete(names, name)
	}
	if len(names) != 0 {
		t.Fatalf("unexpected tools registered: %#v", names)
	}
}

// This test protects the agent-facing comparison guidance and fails if the MCP
// catalog again exposes pointer as an unexplained string.
func TestAutomationMCPExplainsObservationComparisonPointers(t *testing.T) {
	t.Parallel()
	session := connectRecordingMCP(t, newRecordingAutomations(), nil)
	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range tools.Tools {
		if tool.Name != "create_automation" && tool.Name != "replace_automation" {
			continue
		}
		schema, marshalErr := json.Marshal(tool.InputSchema)
		if marshalErr != nil {
			t.Fatalf("marshal %s input schema: %v", tool.Name, marshalErr)
		}
		for _, guidance := range []string{"Observation value itself", "scalar values", "/state/value"} {
			if !strings.Contains(tool.Description+string(schema), guidance) {
				t.Fatalf("%s does not publish %q pointer guidance", tool.Name, guidance)
			}
		}
	}
}

// TestAutomationMCPRejectsMalformedScalarsWhileDecoding verifies modeled failures before service calls.
func TestAutomationMCPRejectsMalformedScalarsWhileDecoding(t *testing.T) {
	t.Parallel()
	id := createdIDForInput(t)
	validDefinition := definitionArguments(t, definitionDocument(t, 1))
	cases := []struct {
		name      string
		tool      string
		arguments map[string]any
		code      string
	}{
		{"missing automation ID", "get_automation", map[string]any{}, "invalid_arguments"},
		{"fractional limit", "list_automations", map[string]any{"limit": 1.5}, "invalid_limit"},
		{
			"negative revision", "delete_automation",
			map[string]any{"automation_id": id, "expected_revision": -1}, "invalid_revision",
		},
		{
			"get_automation with a malformed ID", "get_automation",
			map[string]any{"automation_id": "not-an-id"}, "invalid_automation_id",
		},
		{
			"list_automations below the limit range", "list_automations",
			map[string]any{"limit": 0}, "invalid_limit",
		},
		{
			"list_automations above the limit range", "list_automations",
			map[string]any{"limit": 201}, "invalid_limit",
		},
		{
			"list_automation_history below the limit range", "list_automation_history",
			map[string]any{"automation_id": id, "limit": 0}, "invalid_limit",
		},
		{
			"replace_automation below the revision range", "replace_automation",
			map[string]any{"automation_id": id, "expected_revision": 0, "definition": validDefinition},
			"invalid_revision",
		},
		{
			"delete_automation below the revision range", "delete_automation",
			map[string]any{"automation_id": id, "expected_revision": 0}, "invalid_revision",
		},
		{
			"get_automation_history_entry with a malformed entry ID", "get_automation_history_entry",
			map[string]any{"automation_id": id, "entry_id": "not-an-id"}, "invalid_entry_id",
		},
		{
			"start_automation_run with a malformed ID", "start_automation_run",
			map[string]any{"automation_id": "not-an-id"}, "invalid_automation_id",
		},
		{
			"get_automation with a non-string ID", "get_automation",
			map[string]any{"automation_id": 7}, "invalid_automation_id",
		},
		{
			"get_automation_history_entry with a non-string entry ID", "get_automation_history_entry",
			map[string]any{"automation_id": id, "entry_id": 7}, "invalid_entry_id",
		},
		{
			"list_automations with a non-integer limit", "list_automations",
			map[string]any{"limit": "lots"}, "invalid_limit",
		},
		{
			"delete_automation with a non-integer revision", "delete_automation",
			map[string]any{"automation_id": id, "expected_revision": "one"}, "invalid_revision",
		},
		{
			"delete_automation without the required revision", "delete_automation",
			map[string]any{"automation_id": id}, "invalid_arguments",
		},
	}
	for _, test := range cases {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			recorder := newRecordingAutomations()
			session := connectRecordingMCP(t, recorder, nil)
			result := callAutomationTool(t, session, test.tool, test.arguments)
			_ = toolErrorText(t, result)
			fields := decodeStructuredInto[map[string]any](t, result)
			if message, _ := fields["message"].(string); fields["failure_code"] != test.code || message == "" {
				t.Fatalf("%s failure = %#v, want %s", test.tool, fields, test.code)
			}
			if recorder.callCount != 0 {
				t.Fatalf("malformed scalar reached the service %d times", recorder.callCount)
			}
		})
	}
}

func TestAutomationMCPDecoderRejectsSchemaInvalidDefinition(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, original, replacement, path, code string
	}{
		{"unknown root member", `"name"`, `"unexpected":true,"name"`, "", "unknown_property"},
		{"unknown Step member", `"operation"`, `"unexpected":true,"operation"`, "/steps/0", "unknown_property"},
		{"unknown Trigger kind", `"observation"`, `"bogus"`, "/triggers/0/kind", "unknown_kind"},
		{"unknown disposition", `"applied"`, `"bogus"`, "/triggers/0/dispositions/0", "invalid_definition"},
		{"missing Steps", `,"steps":[` + testStep + `]`, "", "/steps", "missing_property"},
		{"empty Steps", testStep, "", "/steps", "invalid_definition"},
		{
			"empty children", `"steps"`, `"conditions":{"id":"c","kind":"all","children":[]},"steps"`,
			"/conditions/children", "invalid_definition",
		},
		{"unknown Condition member", `"steps"`, `"conditions":{"id":"c","kind":"entity_state","entity_id":` +
			testEntity + `,"value_pointer":"/x","operator":"eq","operand":1,"unexpected":true},"steps"`,
			"/conditions", "unknown_property"},
		{"nested admission expression", `"steps"`, `"conditions":{"id":"not","kind":"not","child":` +
			`{"id":"expr","kind":"expression","expr":"true"}},"steps"`, "/conditions/child/kind", "unknown_kind"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := strings.Replace(testDefinition, test.original, test.replacement, 1)
			assertInvalidDefinition(t, document, test.path, test.code)
		})
	}
}

func TestAutomationMCPMapsStructurallyInvalidDefinitionToToolError(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name, original, replacement, path, code string
	}{
		{"whitespace-only name", `"x"`, `"   "`, "/name", "invalid_definition"},
		{"duplicate Trigger IDs", testTrigger, testTrigger + "," + testTrigger, "/triggers", "invalid_definition"},
		{"duplicate Step IDs", testStep, testStep + "," + testStep, "/steps", "invalid_definition"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			document := strings.Replace(testDefinition, test.original, test.replacement, 1)
			assertInvalidDefinition(t, document, test.path, test.code)
		})
	}
}

// Create and replace must pass exact definition numbers to the service.
// The client receives only the Automation ID and revision.
//
// 9007199254740993 is 2^53+1, the first integer a float64 cannot hold, and
// 18446744073709551615 is [math.MaxUint64]. Send raw JSON so the client
// cannot round the literal before it reaches the server.
func TestAutomationMCPDefinitionNumbersAboveFloat64PrecisionStayExact(t *testing.T) {
	t.Parallel()
	for _, literal := range []string{"9007199254740993", "18446744073709551615"} {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			assertDefinitionNumberSurvivesCreateAndReplace(t, literal)
		})
	}
}

func assertDefinitionNumberSurvivesCreateAndReplace(t *testing.T, literal string) {
	t.Helper()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	document := precisionDefinitionDocument(t, literal)

	createResult := callAutomationTool(t, session, "create_automation",
		json.RawMessage(`{"definition":`+document+`}`))
	if createResult.IsError {
		t.Fatalf("create_automation error = %q", toolErrorText(t, createResult))
	}
	assertExactStepParameters(t, "create_automation", recorder.creations, literal)

	replaceResult := callAutomationTool(t, session, "replace_automation",
		json.RawMessage(`{"automation_id":"`+createdIDForInput(t)+
			`","expected_revision":1,"definition":`+document+`}`))
	if replaceResult.IsError {
		t.Fatalf("replace_automation error = %q", toolErrorText(t, replaceResult))
	}
	if len(recorder.replacements) != 1 {
		t.Fatalf("replacements = %#v, want one", recorder.replacements)
	}
	assertExactStepParameters(t, "replace_automation",
		[]automations.Definition{recorder.replacements[0].definition}, literal)
	for _, result := range []*mcp.CallToolResult{createResult, replaceResult} {
		body := exactToolBody(t, result)
		if len(body) != 2 || body["automation_id"] == nil || body["revision"] == nil {
			t.Fatalf("write receipt = %v", body)
		}
	}
}

// All Automation tools retain complete inputs without advertising outputs.
func TestAutomationMCPOmitsOutputSchemas(t *testing.T) {
	t.Parallel()
	session := connectRecordingMCP(t, newRecordingAutomations(), nil)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	for _, tool := range tools.Tools {
		if tool.OutputSchema != nil || tool.InputSchema == nil {
			t.Fatalf("invalid discovery: %+v", tool)
		}
	}
}

// tools/list publishes the canonical Trigger, Condition, and Step constraints
// for both create_automation and replace_automation.
func TestAutomationMCPDefinitionInputSchemaExposesStrictConstraints(t *testing.T) {
	t.Parallel()
	session := connectRecordingMCP(t, newRecordingAutomations(), nil)

	tools, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	published := make(map[string]*mcp.Tool, len(tools.Tools))
	for _, tool := range tools.Tools {
		published[tool.Name] = tool
	}
	for _, name := range []string{"create_automation", "replace_automation"} {
		tool, registered := published[name]
		if !registered {
			t.Fatalf("tool %q is not registered", name)
		}
		assertDefinitionInputSchema(t, name, tool)
	}
}

// TestAutomationMCPForwardsManualBypass proves start_automation_run translates
// its flat argument into the domain ManualRunInput.
func TestAutomationMCPForwardsManualBypass(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	id := createdIDForInput(t)

	callAutomationTool(t, session, "start_automation_run", map[string]any{
		"automation_id": id, "bypass_conditions": true,
	})
	if len(recorder.manualRuns) != 1 {
		t.Fatalf("manual runs = %#v, want one", recorder.manualRuns)
	}
	want := automations.ManualRunInput{AutomationID: automations.AutomationID(id), BypassConditions: true}
	if recorder.manualRuns[0] != want {
		t.Fatalf("manual run input = %#v, want %#v", recorder.manualRuns[0], want)
	}
}

// TestAutomationMCPForwardsReplacement proves replace_automation translates the
// flat envelope into the domain revision and definition.
func TestAutomationMCPForwardsReplacement(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	id := createdIDForInput(t)

	callAutomationTool(t, session, "replace_automation", map[string]any{
		"automation_id":     id,
		"expected_revision": 7,
		"definition":        definitionArguments(t, definitionDocument(t, 1)),
	})
	if len(recorder.replacements) != 1 {
		t.Fatalf("replacements = %#v, want one", recorder.replacements)
	}
	replacement := recorder.replacements[0]
	if string(replacement.id) != id || replacement.revision != 7 {
		t.Fatalf("replacement = %#v", replacement)
	}
	if replacement.definition.Name != "Office light" || len(replacement.definition.Steps) != 1 {
		t.Fatalf("replacement definition = %#v", replacement.definition)
	}
}

// TestAutomationMCPToolLogsInternalCauseWithoutLeakingIt proves a production
// internal failure on an Automation tool emits one structured server diagnostic
// with safe metadata while the raw service cause stays out of both halves.
func TestAutomationMCPToolLogsInternalCauseWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	const cause = "sqlite: database is locked by /var/lib/hearth/hearth.db"
	service := newRecordingAutomations()
	service.getErr = errors.New(cause)
	var logs bytes.Buffer
	session := connectRecordingMCP(t, service, slog.New(slog.NewJSONHandler(&logs, nil)))

	result := callAutomationTool(t, session, "get_automation", map[string]any{
		"automation_id": createdIDForInput(t),
	})
	if text := toolErrorText(t, result); text != `{"failure_code":"internal_error","message":"internal error"}` {
		t.Fatalf("error text = %q, want the generic message", text)
	}
	if result.StructuredContent == nil {
		t.Fatal("structured content = nil, want the failure fields")
	}
	raw, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatalf("marshal structured content: %v", err)
	}
	if strings.Contains(string(raw), cause) {
		t.Fatalf("structured content leaked the cause: %s", raw)
	}
	var fields map[string]any
	if unmarshalErr := json.Unmarshal(raw, &fields); unmarshalErr != nil {
		t.Fatalf("unmarshal structured content %s: %v", raw, unmarshalErr)
	}
	if fields["failure_code"] != "internal_error" {
		t.Fatalf("failure_code = %#v, want internal_error", fields["failure_code"])
	}

	record := automationMCPLogRecord(t, logs.Bytes())
	if record["level"] != "ERROR" || record["event"] != "mcp.tool_internal_failure" ||
		record["tool"] != "get_automation" {
		t.Fatalf("log record = %#v", record)
	}
	if record["error_code"] != "internal_error" {
		t.Fatalf("log error_code = %#v, want internal_error", record["error_code"])
	}
	if errorType, _ := record["error_type"].(string); errorType == "" {
		t.Fatalf("log error_type = %#v, want a non-empty Go error type name", record["error_type"])
	}
	if _, ok := record["error"]; ok {
		t.Fatalf("log record = %#v, want no raw error field", record)
	}
	if strings.Contains(logs.String(), cause) {
		t.Fatalf("logs leaked the cause: %s", logs.Bytes())
	}
}

func TestAutomationMCPExactIntegerRevision(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	id := createdIDForInput(t)
	definition := definitionDocument(t, 1)
	for _, number := range []string{"1.0", "1e0"} {
		result := callAutomationTool(
			t,
			session,
			"replace_automation",
			json.RawMessage(`{"automation_id":"`+id+`","expected_revision":`+number+`,"definition":`+definition+`}`),
		)
		if result.IsError {
			t.Fatal(toolErrorText(t, result))
		}
	}
	if len(recorder.replacements) != 2 || recorder.replacements[0].revision != 1 ||
		recorder.replacements[1].revision != 1 {
		t.Fatalf("replacements = %#v", recorder.replacements)
	}
	result := callAutomationTool(
		t,
		session,
		"replace_automation",
		json.RawMessage(
			`{"automation_id":"`+id+`","expected_revision":1.0000000000000001,"definition":`+definition+`}`,
		),
	)
	_ = toolErrorText(t, result)
	if fields := decodeStructuredInto[map[string]any](
		t,
		result,
	); fields["failure_code"] != "invalid_revision" ||
		len(recorder.replacements) != 2 {
		t.Fatalf("failure = %v replacements = %#v", fields, recorder.replacements)
	}
}

func TestRunReceiptLifecycleHookIsEnforcedByRegistration(t *testing.T) {
	t.Parallel()
	const id = "aut_01900000-0000-7000-8000-000000000001"
	const runID = "arn_01900000-0000-7000-8000-000000000002"
	for _, test := range []struct {
		code, want string
		wantError  bool
	}{
		{"executor_fault", `{"automation_id":"` + id + `","run_id":"` + runID +
			`","status":"failed","completed_at":"2026-10-21T12:00:00Z","failure_code":"executor_fault"}`, false},
		{"", `{"failure_code":"internal_error","message":"internal error"}`, true},
	} {
		t.Run("failure_code="+test.code, func(t *testing.T) {
			t.Parallel()
			recorder := newRecordingAutomations()
			recorder.manualResult = &automations.Run{
				ID: runID, AutomationID: id,
				State: automations.CompletedRun{
					CompletedAt: time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC),
					Outcome:     automations.FailedRun{FailureCode: test.code},
				},
			}
			server := mcptools.New(mcptools.Config{Name: "test", Version: "1"})
			automationsapi.Register(server, recorder)
			result := callAutomationWireTool(t, server, "start_automation_run", `{"automation_id":"`+id+`"}`)
			if len(recorder.manualRuns) != 1 || result.IsError != test.wantError ||
				string(result.Structured) != test.want {
				t.Fatalf("manual runs = %v, receipt = %s, want %s", recorder.manualRuns, result.Structured, test.want)
			}
		})
	}
}

func TestValueBindingsMCP(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	server := mcptools.New(mcptools.Config{Name: "values", Version: "1"})
	automationsapi.Register(server, recorder)
	invalid := delayDocument(`{"id":"set","kind":"set_variables","assignments_expr":` +
		`{"x":"let private_source = 'private_value'; private_source +"}}`)
	for tool, arguments := range definitionWrites(t, invalid) {
		result := callAutomationWireTool(t, server, tool, string(arguments))
		text := result.Content[0].Text
		fields := exactJSONObject(t, text)
		if !result.IsError || fields["failure_code"] != "invalid_automation" || recorder.callCount != 0 {
			t.Fatalf("%s failure = %v, calls = %d", tool, fields, recorder.callCount)
		}
		diagnostics, _ := fields["diagnostics"].([]any)
		if len(diagnostics) != 1 ||
			diagnostics[0].(map[string]any)["path"] != "/definition/steps/0/assignments_expr/x" {
			t.Fatalf("%s diagnostics = %v", tool, diagnostics)
		}
		if strings.Contains(text, "private_source") || strings.Contains(text, "private_value") {
			t.Fatalf("%s leaked expression source", tool)
		}
	}
	valid := delayDocument(`{"id":"set","kind":"set_variables","assignments":{"x":9007199254740993}}`)
	for tool, arguments := range definitionWrites(t, valid) {
		if result := callAutomationWireTool(t, server, tool, string(arguments)); result.IsError {
			t.Fatalf("%s: %s", tool, result.Structured)
		}
	}
	if len(recorder.creations) != 1 || len(recorder.replacements) != 1 {
		t.Fatalf("creations = %v, replacements = %v", recorder.creations, recorder.replacements)
	}
	for _, definition := range []automations.Definition{recorder.creations[0], recorder.replacements[0].definition} {
		step := definition.Steps[0].Body.(automations.SetVariablesStep)
		if value := step.Assignments["x"].Body.(automations.LiteralValue).Value; string(value) != "9007199254740993" {
			t.Fatalf("assignment x = %s", value)
		}
	}
}

func TestAutomationMCPRejectsMixedNotificationCommand(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	tools := delayTools(t, session)
	document := delayDocument(
		`{"id":"route","kind":"if","conditions":{"id":"manual","kind":"not","child":` +
			`{"id":"tick-match","kind":"trigger","trigger_ids":["tick"]}},"then":[` +
			`{"id":"notify","kind":"notification","destination_id":"ndst_01900000-0000-7000-8000-000000000001",` +
			`"title":"Warning","message":"Static message","operation":"set"}]}`,
	)
	for _, tool := range []string{"create_automation", "replace_automation"} {
		schema := compileDelayContractSchema(t, inputSchemaDefinition(t, tool, tools[tool]), "")
		if schema.Validate(exactJSONObject(t, document)) == nil {
			t.Fatalf("%s discovery accepted mixed notification/Command", tool)
		}
	}
	assertInvalidDefinition(t, document, "/steps/0/then/0", "unknown_property")
}
