package mcpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestAutomationMCPServerPreconditionsAreInternal(t *testing.T) {
	t.Parallel()
	for _, missing := range []string{"devices", "notifications", "functions"} {
		for _, tool := range []string{"create_automation", "replace_automation"} {
			t.Run(missing+"/"+tool, func(t *testing.T) {
				t.Parallel()
				assertMissingValidationMCP(t, missing, tool)
			})
		}
	}
}

func assertMissingValidationMCP(t *testing.T, missing, tool string) {
	t.Helper()
	var validation automations.AutomationDevices = newAPIDevices()
	step := `{"id":"wait","kind":"delay","duration_ms":1}`
	switch missing {
	case "devices":
		validation = nil
	case "notifications":
		step = `{"id":"private-notify","kind":"notification","destination_id":"ndst_01980000-0000-7000-8000-000000000001","title":"","message":"private message"}`
	case "functions":
		step = `{"id":"private-function","kind":"function","adapter_id":"test-functions","function_key":"inspect","contract_fingerprint":"sha256-v1:` + strings.Repeat(
			"a",
			64,
		) + `","arguments":{}}`
	}
	definition := definitionArguments(
		t,
		`{"name":"Private fixture","enabled":true,"triggers":[{"id":"tick","kind":"cron","expression":"* * * * *"}],"steps":[`+step+`]}`,
	)
	session := connectRecordingMCP(
		t,
		automations.NewService(&preconditionWriteTrap{test: t}, validation, automations.Dependencies{}),
		nil,
	)
	arguments := map[string]any{"definition": definition}
	if tool == "replace_automation" {
		arguments["automation_id"] = "aut_01980000-0000-7000-8000-000000000001"
		arguments["expected_revision"] = 1
	}
	assertServerMCPFailure(t, callAutomationTool(t, session, tool, arguments))
}

type preconditionWriteTrap struct {
	automations.Repository

	test *testing.T
}

func (repo *preconditionWriteTrap) CreateAutomation(
	context.Context,
	automations.Definition,
) (automations.Record, error) {
	repo.test.Error("server precondition failure reached a definition write")
	return automations.Record{}, errors.New("unexpected definition write")
}

func (repo *preconditionWriteTrap) ReplaceAutomation(
	context.Context,
	automations.AutomationID,
	int64,
	automations.Definition,
) (automations.Record, error) {
	repo.test.Error("server precondition failure reached a definition write")
	return automations.Record{}, errors.New("unexpected definition write")
}

func assertServerMCPFailure(t *testing.T, result *mcp.CallToolResult) {
	t.Helper()
	content := decodeStructuredInto[map[string]any](t, result)
	want := map[string]any{"failure_code": "internal_error", "message": "internal error"}
	if !result.IsError || toolErrorText(t, result) != `{"failure_code":"internal_error","message":"internal error"}` ||
		!reflect.DeepEqual(content, want) {
		raw, _ := json.Marshal(result)
		t.Errorf("server precondition result=%s, want safe internal_error", raw)
	}
}
