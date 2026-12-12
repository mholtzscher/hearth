//nolint:testpackage // Exercises app-owned control routing for held function invocations.
package simulator

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/synctest"

	"github.com/mholtzscher/hearth/sdk/adapter"
	simscripted "github.com/mholtzscher/hearth/simulator/scripted"
)

func functionControlRuntime(t *testing.T) *simscripted.FunctionRuntime {
	t.Helper()
	runtime, err := simscripted.NewFunctionRuntime([]simscripted.FunctionSpec{{
		Key: "hold", Description: "Hold",
		InputSchema:  map[string]any{"type": "object"},
		OutputSchema: map[string]any{"type": "object"},
		Hold:         true,
	}})
	if err != nil {
		t.Fatal(err)
	}
	return runtime
}

// The control channel exposes only pending invocation identities. Core owns history.
func TestFunctionControlReleasesHeldInvocation(t *testing.T) {
	t.Parallel()
	synctest.Test(t, func(t *testing.T) {
		runtime := functionControlRuntime(t)
		mux := http.NewServeMux()
		registerFunctionControls(mux, map[string]*simscripted.FunctionRuntime{"sim-functions": runtime})

		const path = "/v1/sim/functions/invocations"
		assertPending := func(want []map[string]string) {
			t.Helper()
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(http.MethodGet, path, nil))
			if response.Code != http.StatusOK {
				t.Fatalf("pending status = %d", response.Code)
			}
			var pending []map[string]string
			if err := json.Unmarshal(response.Body.Bytes(), &pending); err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(pending, want) {
				t.Fatalf("pending holds = %#v, want %#v", pending, want)
			}
		}
		release := func(want int) {
			t.Helper()
			response := httptest.NewRecorder()
			mux.ServeHTTP(response, httptest.NewRequest(http.MethodPost, path+"/afi_exact/release", nil))
			if response.Code != want {
				t.Fatalf("release status = %d, want %d", response.Code, want)
			}
		}

		assertPending([]map[string]string{})
		release(http.StatusNotFound)
		ctx, cancel := context.WithTimeout(t.Context(), sessionFailureWait)
		defer cancel()
		done := make(chan adapter.FunctionResult, 1)
		go func() {
			done <- runtime.Functions()[0].Handler(ctx, adapter.FunctionRequest{
				InvocationID: "afi_exact", Arguments: json.RawMessage(`{"private":true}`),
			})
		}()
		synctest.Wait()
		assertPending([]map[string]string{{"adapter_id": "sim-functions", "invocation_id": "afi_exact"}})
		release(http.StatusNoContent)
		result := <-done
		if _, ok := result.(adapter.FunctionSucceeded); !ok {
			t.Fatalf("released result = %#v", result)
		}
		assertPending([]map[string]string{})
		release(http.StatusNotFound)
	})
}
