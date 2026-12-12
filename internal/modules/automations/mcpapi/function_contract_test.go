package mcpapi_test

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestFunctionMCPAuthoringErrorsPreserveStepAndReason(t *testing.T) {
	t.Parallel()
	for _, operation := range []string{"create_automation", "replace_automation"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			stub := newRecordingAutomations()
			stub.saveErr = fmt.Errorf("private diagnostic: %w", &automations.FunctionReferenceError{
				StepID: "nested-function", ReasonCode: "function_contract_changed",
			})
			session := connectRecordingMCP(t, stub, nil)
			document := delayDocument(
				`{"id":"nested-function","kind":"function","adapter_id":"synthetic-functions","function_key":"inspect","contract_fingerprint":"sha256-v1:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","arguments":{}}`,
			)
			arguments := map[string]any{"definition": json.RawMessage(document)}
			if operation == "replace_automation" {
				arguments["automation_id"] = createdIDForInput(t)
				arguments["expected_revision"] = 1
			}
			result := callAutomationTool(t, session, operation, arguments)
			text := toolErrorText(t, result)
			failure := decodeStructuredInto[map[string]any](t, result)
			if failure["failure_code"] != "invalid_automation" || failure["step_id"] != "nested-function" ||
				failure["reason_code"] != "function_contract_changed" || strings.Contains(text, "private diagnostic") ||
				stub.callCount != 1 {
				t.Fatalf("authoring error lost safe Function details: %s calls=%d", text, stub.callCount)
			}
		})
	}
}

func TestFunctionMCPDefinitionDiscoveryIsStrict(t *testing.T) {
	t.Parallel()
	session := connectRecordingMCP(t, newRecordingAutomations(), nil)
	tools := delayTools(t, session)
	for _, operation := range []string{"create_automation", "replace_automation"} {
		t.Run(operation, func(t *testing.T) {
			t.Parallel()
			schema := compileDelayContractSchema(t, inputSchemaDefinition(t, operation, tools[operation]), "#")
			valid := exactJSONObject(
				t,
				delayDocument(
					`{"id":"inspect","kind":"function","adapter_id":"synthetic-functions","function_key":"inspect","contract_fingerprint":"sha256-v1:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","arguments":{"sequence":9007199254740993}}`,
				),
			)
			if err := schema.Validate(valid); err != nil {
				t.Fatalf("published authoring schema rejects a Function leaf: %v", err)
			}
			leaf := valid["steps"].([]any)[0].(map[string]any)
			leaf["operation"] = "set"
			if schema.Validate(valid) == nil {
				t.Fatal("Function definition accepted Command fields")
			}
			delete(leaf, "operation")
			delete(leaf, "contract_fingerprint")
			if schema.Validate(valid) == nil {
				t.Fatal("Function definition accepted an unpinned contract")
			}
		})
	}
}
