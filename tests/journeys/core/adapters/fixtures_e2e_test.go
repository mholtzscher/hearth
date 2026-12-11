//go:build e2e

package adapters_test

import (
	"encoding/json"
	"os"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	adapterssqlite "github.com/mholtzscher/hearth/internal/modules/adapters/sqlite"
	platformdb "github.com/mholtzscher/hearth/internal/platform/db"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

const functionExactObject = `{"sequence":9007199254740993,"tiny":1e-10000,"zero":0e10000}`

// TestMain supplies the synthetic model credential Core requires at startup;
// no Adapter journey reaches a model provider.
func TestMain(m *testing.M) {
	if err := os.Setenv("HEARTH_OPENAI_API_KEY", "test-model-api-key"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func seedInterruptedFunctionInvocation(t *testing.T, path string) adapters.InvocationID {
	t.Helper()
	database, err := platformdb.Open(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	defer func() { _ = database.Close() }()
	repository := adapterssqlite.NewAdapterRepository(database, adapters.DiscardInvocationCompleted)
	function, err := repository.GetFunction(t.Context(), "restart-functions", "inspect")
	if err != nil {
		t.Fatal(err)
	}
	id, err := adapters.NewInvocationID()
	if err != nil {
		t.Fatal(err)
	}
	prepared, err := adapters.PrepareInvocation(
		function,
		adapters.InvokeInput{
			AdapterID:       function.AdapterID,
			FunctionKey:     function.Descriptor.Key,
			CatalogRevision: function.CatalogRevision,
			Arguments:       json.RawMessage(functionExactObject),
		},
		id,
		// Synthetic pre-correction wall time, with no host-clock change.
		time.Now().UTC().Add(time.Hour),
	)
	if err != nil {
		t.Fatal(err)
	}
	invocation, err := repository.Admit(t.Context(), prepared)
	if err != nil {
		t.Fatal(err)
	}
	return invocation.ID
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

func assertExactFunctionInvocation(t *testing.T, invocation adaptersapi.InvocationBody) {
	t.Helper()
	assertFunctionInvocationResult(t, invocation, functionExactObject)
}

func assertFunctionInvocationResult(t *testing.T, invocation adaptersapi.InvocationBody, result string) {
	t.Helper()
	if invocation.ID == "" || invocation.Status != "succeeded" || invocation.CompletedAt == nil ||
		string(invocation.Arguments) != functionExactObject || string(invocation.Result) != result {
		t.Fatalf("exact retained successful invocation: %+v", invocation)
	}
}
