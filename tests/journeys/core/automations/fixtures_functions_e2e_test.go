//go:build e2e

package automations_test

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"reflect"
	"regexp"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	adaptersmcp "github.com/mholtzscher/hearth/internal/modules/adapters/mcpapi"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

const automationFunctionAdapter = "automation-functions"

const functionExactObject = `{"sequence":9007199254740993,"tiny":1e-10000,"zero":0e10000}`

// Automation outputs must enter the strict expression environment. Keep opaque
// vendor arguments adversarial, but return a representable successful value.
const automationFunctionOutput = `{"sequence":9007199254740993,"tiny":0.125,"zero":0}`

// These DTOs deliberately decode the public JSON rather than sharing production
// mappers: missing fields and lossy numeric conversions must be observable.
type automationFunctionDiscovery struct {
	CatalogRevision     string `json:"catalog_revision"`
	ContractFingerprint string `json:"contract_fingerprint"`
	Callable            bool   `json:"callable"`
}

type automationFunctionEvidence struct {
	StepID      string     `json:"step_id"`
	Sequence    int        `json:"sequence"`
	Kind        string     `json:"kind"`
	Phase       string     `json:"phase"`
	StartedAt   time.Time  `json:"started_at"`
	CompletedAt *time.Time `json:"completed_at"`
	Evidence    struct {
		Output       json.RawMessage `json:"output"`
		ValueFailure *struct {
			Field       string `json:"field"`
			FailureCode string `json:"failure_code"`
		} `json:"value_failure"`
		InvocationID      string `json:"invocation_id"`
		CatalogRevision   string `json:"catalog_revision"`
		InvocationOutcome string `json:"invocation_outcome"`
		ReasonCode        string `json:"reason_code"`
	} `json:"evidence"`
}

type automationFunctionRun struct {
	Status      string                       `json:"status"`
	FailureCode string                       `json:"failure_code"`
	Executions  []automationFunctionEvidence `json:"executions"`
	Snapshot    json.RawMessage              `json:"snapshot"`
	Cause       struct {
		Kind string `json:"kind"`
		Fact struct {
			Family   string `json:"family"`
			EntityID string `json:"entity_id"`
			EventID  string `json:"event_id"`
			Name     string `json:"name"`
		} `json:"fact"`
	} `json:"cause"`
}

func startAutomationFunctionSDK(
	t *testing.T,
	url string,
	timeout int,
	calls chan<- adapter.FunctionRequest,
) *adapter.Session {
	t.Helper()
	session, err := adapter.Connect(t.Context(), adapter.Config{
		AdapterID:       automationFunctionAdapter,
		SoftwareName:    "synthetic-automation-functions",
		SoftwareVersion: "1",
		NATSURL:         url,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = session.Close() })
	function := expressionIntegrationFunction(
		func(_ context.Context, request adapter.FunctionRequest) adapter.FunctionResult {
			calls <- request
			return adapter.FunctionSucceeded{Result: json.RawMessage(automationFunctionOutput)}
		},
	)
	function.Descriptor.TimeoutMS = timeout
	if _, err = session.StartFunctionServer(t.Context(), []adapter.Function{function}); err != nil {
		t.Fatal(err)
	}
	return session
}

func discoverAutomationFunction(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	mcpClient *mcp.ClientSession,
) automationFunctionDiscovery {
	t.Helper()
	path := "/v1/adapters/" + automationFunctionAdapter + "/functions"
	detail := coreharness.DecodeNotification[automationFunctionDiscovery](t,
		coreharness.SuccessfulFunctionCoreRequest(t, client, core, http.MethodGet, path+"/inspect", ""))
	if !detail.Callable || detail.CatalogRevision == "" ||
		!regexp.MustCompile(`^sha256-v1:[0-9a-f]{64}$`).MatchString(detail.ContractFingerprint) {
		t.Fatalf("discovery lacks callable contract: %+v", detail)
	}
	for _, raw := range [][]byte{
		coreharness.SuccessfulFunctionCoreRequest(t, client, core, http.MethodGet, path, ""),
		coreharness.AutomationFunctionsMCP(t, mcpClient, "list_adapter_functions", `{"adapter_id":"`+automationFunctionAdapter+`"}`),
	} {
		page := coreharness.DecodeNotification[struct {
			Items []automationFunctionDiscovery `json:"items"`
		}](t, raw)
		if len(page.Items) != 1 || page.Items[0] != detail {
			t.Fatalf("list/detail disagree: %s, detail %+v", raw, detail)
		}
	}
	mcpDetail := coreharness.DecodeNotification[automationFunctionDiscovery](
		t,
		coreharness.AutomationFunctionsMCP(
			t,
			mcpClient,
			"get_adapter_function",
			`{"adapter_id":"`+automationFunctionAdapter+`","function_key":"inspect"}`,
		),
	)
	if mcpDetail != detail {
		t.Fatalf("HTTP/MCP discovery disagree: %+v / %+v", detail, mcpDetail)
	}
	return detail
}

func automationFunctionDefinition(entity, fingerprint string) string {
	return fmt.Sprintf(
		`{"name":"Inspect precise values","enabled":true,"triggers":[{"id":"press","kind":"entity_event","entity_id":%q,"event_name":"single_press"}],"steps":[{"id":"inspect","kind":"function","adapter_id":%q,"function_key":"inspect","contract_fingerprint":%q,"arguments":%s}]}`,
		entity,
		automationFunctionAdapter,
		fingerprint,
		functionExactObject,
	)
}

func readAutomationFunctionRun(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	automationID, runID string,
) automationFunctionRun {
	t.Helper()
	raw := coreharness.SuccessfulFunctionCoreRequest(t, client, core, http.MethodGet,
		"/v1/automations/"+automationID+"/history/"+runID, "")
	entry := coreharness.DecodeNotification[struct {
		Kind string                `json:"kind"`
		Run  automationFunctionRun `json:"run"`
	}](t, raw)
	if entry.Kind != "run" || entry.Run.Executions == nil {
		t.Fatalf("not canonical Run detail with executions array: %s", raw)
	}
	return entry.Run
}

func awaitAutomationFunctionRun(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	automationID string,
	previous map[string]bool,
) string {
	t.Helper()
	var id string
	coreharness.Eventually(t, 15*time.Second, func() (bool, error) {
		raw := coreharness.SuccessfulFunctionCoreRequest(
			t,
			client,
			core,
			http.MethodGet,
			"/v1/automations/"+automationID+"/history",
			"",
		)
		page := coreharness.DecodeNotification[struct {
			Items []struct {
				ID     string `json:"id"`
				Kind   string `json:"kind"`
				Status string `json:"status"`
			} `json:"items"`
		}](t, raw)
		for _, item := range page.Items {
			if item.Kind == "run" && item.Status != "running" && !previous[item.ID] {
				id = item.ID
				return true, nil
			}
		}
		return false, nil
	})
	previous[id] = true
	return id
}

func assertAutomationFunctionSuccess(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	mcpClient *mcp.ClientSession,
	automationID, runID, revision, cause string,
	calls <-chan adapter.FunctionRequest,
) string {
	t.Helper()
	run := readAutomationFunctionRun(t, client, core, automationID, runID)
	if run.Status != "succeeded" || run.Cause.Kind != cause || len(run.Executions) != 1 {
		t.Fatalf("successful Function Run: %+v", run)
	}
	execution := run.Executions[0]
	evidence := execution.Evidence
	if execution.StepID != "inspect" || execution.Sequence != 0 || execution.Kind != "function" ||
		execution.Phase != "succeeded" ||
		evidence.CatalogRevision != revision || evidence.InvocationOutcome != "succeeded" ||
		string(evidence.Output) != automationFunctionOutput ||
		execution.StartedAt.IsZero() || execution.CompletedAt == nil || execution.CompletedAt.Before(execution.StartedAt) {
		t.Fatalf("Function success evidence: %+v", evidence)
	}
	select {
	case request := <-calls:
		if request.InvocationID != evidence.InvocationID || request.FunctionKey != "inspect" ||
			string(request.Arguments) != functionExactObject || request.Deadline.IsZero() {
			t.Fatalf("SDK payload does not match retained reservation: %+v / %+v", request, evidence)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("successful Run has no SDK request")
	}
	raw := coreharness.SuccessfulFunctionCoreRequest(
		t,
		client,
		core,
		http.MethodGet,
		"/v1/adapter-function-invocations/"+evidence.InvocationID,
		"",
	)
	invocation := coreharness.DecodeNotification[adaptersapi.InvocationBody](t, raw)
	assertFunctionInvocationResult(t, invocation, automationFunctionOutput)
	if invocation.ID != evidence.InvocationID || invocation.CatalogRevision != revision ||
		invocation.AdapterID != automationFunctionAdapter {
		t.Fatalf("linked Invocation: %+v", invocation)
	}
	mcpInvocation := coreharness.DecodeNotification[adaptersmcp.InvocationDetail](t,
		coreharness.AutomationFunctionsMCP(t, mcpClient, "get_adapter_function_invocation",
			fmt.Sprintf(`{"invocation_id":%q}`, evidence.InvocationID)))
	assertFunctionMCPResult(t, mcpInvocation, evidence.InvocationID, automationFunctionOutput)
	mcpRun := coreharness.DecodeNotification[automationFunctionRun](t, coreharness.AutomationFunctionsMCP(t, mcpClient,
		"get_automation_history_entry", fmt.Sprintf(`{"automation_id":%q,"entry_id":%q}`, automationID, runID)))
	if mcpRun.Status != run.Status || len(mcpRun.Executions) != 1 ||
		!reflect.DeepEqual(mcpRun.Executions[0], execution) ||
		string(mcpRun.Snapshot) != string(run.Snapshot) {
		t.Fatalf("HTTP/MCP canonical evidence differs: %+v / %+v", run, mcpRun)
	}
	return evidence.InvocationID
}

func expressionIntegrationFunction(handler adapter.FunctionHandler) adapter.Function {
	function := exactIntegrationFunction(handler)
	function.Descriptor.OutputSchema = json.RawMessage(
		`{"type":"object","properties":{"sequence":{"type":"integer"},"tiny":{"type":"number"},"zero":{"type":"number"}},"required":["sequence","tiny","zero"],"additionalProperties":false}`,
	)
	return function
}

func exactIntegrationFunction(handler adapter.FunctionHandler) adapter.Function {
	schema := json.RawMessage(
		`{"type":"object","properties":{"sequence":{"type":"integer","const":9007199254740993},"tiny":{"type":"number","const":1e-10000},"zero":{"type":"number","const":0e10000}},"required":["sequence","tiny","zero"],"additionalProperties":false}`,
	)
	return adapter.Function{
		Descriptor: adapter.FunctionDescriptor{Key: "inspect", Description: "Return the supplied sequence",
			InputSchema: schema, OutputSchema: schema, TimeoutMS: 60000},
		Handler: handler,
	}
}

func assertFunctionInvocationResult(t *testing.T, invocation adaptersapi.InvocationBody, result string) {
	t.Helper()
	if invocation.ID == "" || invocation.Status != "succeeded" || invocation.CompletedAt == nil ||
		string(invocation.Arguments) != functionExactObject || string(invocation.Result) != result {
		t.Fatalf("exact retained successful invocation: %+v", invocation)
	}
}

func assertFunctionMCPResult(t *testing.T, detail adaptersmcp.InvocationDetail, id, result string) {
	t.Helper()
	if detail.InvocationID != id || detail.Status != "succeeded" || detail.CompletedAt == nil ||
		string(detail.Arguments) != functionExactObject || string(detail.Result) != result {
		t.Fatalf("exact retained MCP evidence: %+v", detail)
	}
}
