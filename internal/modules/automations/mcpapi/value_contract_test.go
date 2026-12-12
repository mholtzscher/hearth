package mcpapi //nolint:testpackage // Test MCP argument and result boundaries independently.

import (
	"bytes"
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/automations"
)

//nolint:gocognit // Provider success, value-flow failure and pre-reservation failure share the exact public-detail/schema oracle.
func TestRunDetailMCPMapsUnifiedValueOutcomes(t *testing.T) {
	t.Parallel()
	at := time.Date(2026, 10, 25, 12, 0, 0, 0, time.UTC)
	for _, test := range []struct {
		name    string
		details automations.StepExecutionDetails
	}{
		{"scalar", automations.FunctionExecutionDetails{StartedAt: at, InvocationID: adapters.InvocationID("afi_01900000-0000-7000-8000-000000000001"), Arguments: json.RawMessage(`{}`), State: automations.FunctionSucceeded{CompletedAt: at, CatalogRevision: adapters.CatalogID("afc_01900000-0000-7000-8000-000000000001")}, Output: json.RawMessage(`9007199254740993`)}},
		{"provider success value failure", automations.FunctionExecutionDetails{StartedAt: at, InvocationID: adapters.InvocationID("afi_01900000-0000-7000-8000-000000000001"), Arguments: json.RawMessage(`{}`), State: automations.FunctionSucceeded{CompletedAt: at, CatalogRevision: adapters.CatalogID("afc_01900000-0000-7000-8000-000000000001")}, ValueFailure: &automations.ValueFailure{FailureCode: "expression_limit"}}},
		{"pre-reservation", automations.ValueFailureExecutionDetails{StepKind: automations.StepKindNotification, At: at, Failure: automations.ValueFailure{Field: "title", FailureCode: "expression_evaluation"}}},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			step := `{"id":"f","kind":"function","adapter_id":"example","function_key":"run","contract_fingerprint":"sha256-v1:0123456789abcdef0123456789abcdef0123456789abcdef0123456789abcdef","arguments":{}}`
			if test.name == "pre-reservation" {
				step = `{"id":"f","kind":"notification","destination_id":"ndst_01900000-0000-7000-8000-000000000001","title_expr":"vars.missing.nested","message":"hello"}`
			}
			snapshot, err := automations.DecodeDefinition(
				json.RawMessage(
					`{"name":"Values","enabled":true,"triggers":[{"id":"tick","kind":"cron","expression":"* * * * *"}],"variables":{"n":9007199254740993},"steps":[` + step + `]}`,
				),
			)
			if err != nil {
				t.Fatal(err)
			}
			run := automations.NewRunSnapshot(
				automations.Record{ID: "aut_01980000-0000-7000-8000-000000000001", Revision: 1, Definition: snapshot},
				"arn_01980000-0000-7000-8000-000000000001",
				automations.ManualCause{},
				nil,
				automations.NotConfiguredDecision(),
				at,
			)
			run.ValueInitialization = &automations.RunValueInitialization{
				RecordedAt: at,
				Body:       automations.ValuesInitialized{Values: json.RawMessage(`{"n":9007199254740993}`)},
			}
			run.Executions = []automations.StepExecution{{StepID: "f", Sequence: 0, Details: test.details}}
			if test.name == "scalar" {
				run.State = automations.CompletedRun{CompletedAt: at, Outcome: automations.SucceededRun{}}
			} else {
				code := "expression_limit"
				if test.name == "pre-reservation" {
					code = "expression_evaluation"
				}
				run.State = automations.CompletedRun{CompletedAt: at, Outcome: automations.FailedRun{FailureCode: code}}
			}
			detail, err := runDetail(run)
			if err != nil {
				t.Fatal(err)
			}
			raw, err := json.Marshal(detail)
			if err != nil {
				t.Fatal(err)
			}
			var document map[string]any
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.UseNumber()
			if err = decoder.Decode(&document); err != nil {
				t.Fatal(err)
			}
			assertValueEvidence(t, document, test.name)
			if err = compileResultContract(t, "historyDetail", "").Validate(document); err != nil {
				t.Fatalf("published schema: %v", err)
			}
		})
	}
}

func assertValueEvidence(t *testing.T, document map[string]any, scenario string) {
	t.Helper()
	initialization := document["value_initialization"].(map[string]any)
	if document["data_evidence"] != "recorded" ||
		initialization["values"].(map[string]any)["n"] != json.Number("9007199254740993") {
		t.Fatalf("initialization = %v", document)
	}
	executions := document["executions"].([]any)
	if len(executions) != 1 {
		t.Fatalf("executions = %v", executions)
	}
	execution := executions[0].(map[string]any)
	evidence := execution["evidence"].(map[string]any)
	switch scenario {
	case "scalar":
		if evidence["output"] != json.Number("9007199254740993") {
			t.Fatalf("output = %v", evidence)
		}
	case "provider success value failure":
		if evidence["invocation_outcome"] != "succeeded" ||
			evidence["value_failure"].(map[string]any)["failure_code"] != "expression_limit" {
			t.Fatalf("provider and value outcomes = %v", execution)
		}
	case "pre-reservation":
		if _, reserved := evidence["attempt_id"]; reserved ||
			evidence["value_failure"].(map[string]any)["failure_code"] != "expression_evaluation" {
			t.Fatalf("pre-reservation evidence = %v", execution)
		}
	}
}
