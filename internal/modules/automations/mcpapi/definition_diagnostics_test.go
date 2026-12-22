package mcpapi //nolint:testpackage // The registered tools own diagnostic details independently of HTTP.

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

type mcpDefinitionDiagnosticCase struct {
	name, conditions, steps, path, code, step, condition string
	span                                                 map[string]any
}

func TestDefinitionDiagnosticsLocateMCPArgumentsWithoutValues(t *testing.T) {
	t.Parallel()
	const leaf = `{"id":"gate","kind":"entity_state","entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab","value_pointer":"","operator":"gt","operand":true}`
	const delay = `{"id":"wait","kind":"delay","duration_ms":1}`
	for _, test := range []mcpDefinitionDiagnosticCase{
		{"equal times", `{"id":"gate","kind":"date_time","time":{"start":"15:00","end":"15:00"}}`, delay, "/conditions/time/end", "invalid_condition", "", "gate", nil},
		{"root", leaf, delay, "/conditions", "invalid_condition", "", "gate", nil},
		{"nested", `{"id":"all","kind":"all","children":[` + leaf + `]}`, delay, "/conditions/children/0", "invalid_condition", "", "gate", nil},
		{"Unicode syntax", "", `{"id":"branch","kind":"if","conditions":{"id":"syntax","kind":"expression","expr":"'私' + )"},"then":[` + delay + `]}`, "/steps/0/conditions/expr", "expression_type", "branch", "syntax", map[string]any{"start": float64(8), "end": float64(9)}},
		{"Function", "", `{"id":"lookup","kind":"function","adapter_id":"demo","function_key":"inspect","contract_fingerprint":"sha256-v1:` + strings.Repeat("0", 64) + `","arguments":{"SENSITIVE":true}}`, "/steps/0", "function_not_found", "lookup", "", nil},
		{"nested Function", "", `{"id":"branch","kind":"if","conditions":{"id":"yes","kind":"expression","expr":"true"},"then":[{"id":"lookup","kind":"function","adapter_id":"demo","function_key":"inspect","contract_fingerprint":"sha256-v1:` + strings.Repeat("0", 64) + `","arguments":{"SENSITIVE":true}}]}`, "/steps/0/then/0", "function_not_found", "lookup", "", nil},
	} {
		for _, tool := range []string{"create_automation", "replace_automation"} {
			t.Run(test.name+"/"+tool, func(t *testing.T) {
				t.Parallel()
				exerciseMCPDefinitionDiagnostic(t, tool, test)
			})
		}
	}
}

// TestDefinitionShapeDiagnosticsReachMCPCallers replays the step shapes the
// household agent submitted. The definition decoder, not SDK input validation,
// must own the failure so the tool result carries locatable diagnostics.
func TestDefinitionShapeDiagnosticsReachMCPCallers(t *testing.T) {
	t.Parallel()
	const command = `{"id":"on_fan","kind":"command","entity_id":"ent_01890f47-7a6b-7c4d-8e9f-0123456789ab","operation":"set","parameters":{"value":true}`
	stepKinds := []any{
		"command",
		"if",
		"choose",
		"delay",
		"notification",
		"function",
		"set_variables",
		"read_state",
		"sub_automation",
	}
	commandProperties := []any{"entity_id", "id", "kind", "operation", "parameters", "parameters_expr"}
	for _, test := range []struct {
		name, steps string
		want        []any
	}{
		{
			name:  "unknown Command property",
			steps: command + `,"when":{"trigger_id":"single_press"}}`,
			want: []any{map[string]any{
				"code": "unknown_property", "path": "/definition/steps/0", "allowed": commandProperties,
			}},
		},
		{
			name:  "unknown Step kind",
			steps: `{"id":"single_on","kind":"branch","condition":{"trigger_id":"single_press"},"then":[` + command + `}]}`,
			want: []any{map[string]any{
				"code": "unknown_kind", "path": "/definition/steps/0/kind", "allowed": stepKinds,
			}},
		},
		{"invalid month in If", `{"id":"check","kind":"if","conditions":{"id":"gate","kind":"date_time","months":[13]},"then":[` + command + `}]}`, []any{map[string]any{
			"code": "invalid_definition", "path": "/definition/steps/0/conditions/months/0",
		}}},
	} {
		for _, tool := range []string{"create_automation", "replace_automation"} {
			t.Run(test.name+"/"+tool, func(t *testing.T) {
				t.Parallel()
				arguments := `{"definition":{"name":"Office button","enabled":true,"triggers":[{"id":"single_press","kind":"cron","expression":"* * * * *"}],"steps":[` + test.steps + `]}`
				if tool == "replace_automation" {
					arguments += `,"automation_id":"aut_01890f47-7a6b-7c4d-8e9f-0123456789ab","expected_revision":1`
				}
				server := mcptools.New(mcptools.Config{Name: "Diagnostics", Version: "test"})
				Register(
					server,
					automations.NewService(nil, &diagnosticDefinitionDevices{}, automations.Dependencies{}),
				)
				details := definitionDiagnosticCall(t, server, tool, arguments+`}`)
				if !reflect.DeepEqual(details["diagnostics"], test.want) {
					t.Fatalf("diagnostics=%v want=%v", details["diagnostics"], test.want)
				}
			})
		}
	}
}

func exerciseMCPDefinitionDiagnostic(t *testing.T, tool string, test mcpDefinitionDiagnosticCase) {
	t.Helper()
	definition := `{"name":"SENSITIVE-name","enabled":true,"triggers":[{"id":"clock","kind":"cron","expression":"* * * * *"}],"steps":[` + test.steps + `]`
	if test.conditions != "" {
		definition += `,"conditions":` + test.conditions
	}
	definition += `}`
	arguments := `{"definition":` + definition
	if tool == "replace_automation" {
		arguments += `,"automation_id":"aut_01890f47-7a6b-7c4d-8e9f-0123456789ab","expected_revision":1`
	}
	arguments += `}`
	server := mcptools.New(mcptools.Config{Name: "Diagnostics", Version: "test"})
	service := automations.NewService(
		nil,
		&diagnosticDefinitionDevices{},
		automations.Dependencies{Functions: &diagnosticDefinitionFunctions{}},
	)
	Register(server, service)
	result := definitionDiagnosticCall(t, server, tool, arguments)
	details := result
	want := map[string]any{"code": test.code, "path": "/definition" + test.path}
	if test.step != "" {
		want["step_id"] = test.step
	}
	if test.condition != "" {
		want["condition_id"] = test.condition
	}
	if test.span != nil {
		want["span"] = test.span
	}
	if !reflect.DeepEqual(details["diagnostics"], []any{want}) {
		t.Errorf("details=%v want diagnostics=%v", details, want)
	}
	if test.code != "function_not_found" && details["path"] != test.path {
		t.Errorf("legacy path changed: %v", details)
	}
}

func definitionDiagnosticCall(t *testing.T, server *mcptools.Server, tool, arguments string) map[string]any {
	t.Helper()
	request := httptest.NewRequest(
		http.MethodPost,
		"/mcp",
		strings.NewReader(
			`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+tool+`","arguments":`+arguments+`}}`,
		),
	)
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	response := httptest.NewRecorder()
	server.HTTPHandler().ServeHTTP(response, request)
	if response.Code != 200 {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
	}
	payload := response.Body.String()
	for line := range strings.SplitSeq(payload, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			payload = data
			break
		}
	}
	var wire struct {
		Result struct {
			IsError    bool            `json:"isError"`
			Structured json.RawMessage `json:"structuredContent"`
			Content    []struct {
				Text string `json:"text"`
			} `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(payload), &wire); err != nil {
		t.Fatal(err)
	}
	var structured map[string]any
	if err := json.Unmarshal(wire.Result.Structured, &structured); err != nil {
		t.Fatal(err)
	}
	if len(wire.Result.Content) != 1 || wire.Result.Content[0].Text != string(wire.Result.Structured) {
		t.Fatalf("failure text and structured JSON differ: %s", payload)
	}
	if !wire.Result.IsError || structured["failure_code"] != "invalid_automation" {
		t.Fatalf("unexpected tool failure: %s", response.Body.String())
	}
	if strings.Contains(response.Body.String(), "SENSITIVE") || strings.Contains(response.Body.String(), "私") {
		t.Fatal("source or input value leaked")
	}
	return structured
}

type diagnosticDefinitionDevices struct{ automations.AutomationDevices }
type diagnosticDefinitionFunctions struct {
	automations.AutomationFunctions
}

func (*diagnosticDefinitionFunctions) ValidateContractInput(
	context.Context,
	adapters.ContractInput,
) (json.RawMessage, error) {
	return nil, adapters.ErrFunctionNotFound
}
