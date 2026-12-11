//go:build e2e

package adapters_test

import (
	"context"
	"net/http"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

// A6/A8/A9: real Core shutdown must withdraw readiness without abandoning an
// admitted function. Restart must retain its catalog and success, recover an
// interrupted admission as unknown, and never replay that admission.
func TestFunctionIntegrationCoreDrainAndRestartWithoutReplay(t *testing.T) {
	t.Parallel()
	broker := coreharness.StartNATS(t)
	config := coreharness.Config(t, broker.ClientURL())
	first := coreharness.Start(t, config)
	session, err := adapter.Connect(
		t.Context(),
		adapter.Config{
			AdapterID:       "restart-functions",
			SoftwareName:    "controlled-functions",
			SoftwareVersion: "1",
			NATSURL:         broker.ClientURL(),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	// Registered after the first Core's cleanup, so close while Core can release.
	t.Cleanup(func() { _ = session.Close() })
	entered, release := make(chan struct{}), make(chan struct{})
	var once sync.Once
	unblock := func() { once.Do(func() { close(release) }) }
	t.Cleanup(unblock)
	var calls atomic.Int32
	_, err = session.StartFunctionServer(
		t.Context(),
		[]adapter.Function{
			exactIntegrationFunction(func(_ context.Context, request adapter.FunctionRequest) adapter.FunctionResult {
				if calls.Add(1) == 1 {
					close(entered)
					<-release
				}
				return adapter.FunctionSucceeded{Result: request.Arguments}
			}),
		},
	)
	if err != nil {
		t.Fatal(err)
	}
	client := coreharness.HTTPClient(t)
	path := "/v1/adapters/restart-functions/functions/inspect"
	raw := coreharness.SuccessfulFunctionCoreRequest(t, client, first, http.MethodGet, path, "")
	function := coreharness.DecodeNotification[adaptersapi.FunctionBody](t, raw)
	body := `{"catalog_revision":"` + function.CatalogRevision + `","arguments":` + functionExactObject + `}`
	responseDone := make(chan struct{})
	var invokeStatus int
	var invokeRaw []byte
	var invokeErr error
	go func() {
		invokeStatus, invokeRaw, invokeErr = coreharness.FunctionNetworkRequest(
			t.Context(),
			client,
			first.Address,
			http.MethodPost,
			path+"/invocations",
			body,
		)
		close(responseDone)
	}()
	t.Cleanup(func() {
		unblock()
		select {
		case <-responseDone:
		case <-time.After(10 * time.Second):
			t.Error("HTTP invocation did not join")
		}
	})
	select {
	case <-entered:
	case <-time.After(10 * time.Second):
		t.Fatal("SDK handler never started")
	}
	first.Cancel()
	coreharness.Eventually(t, 5*time.Second, func() (bool, error) {
		code, _, requestErr := coreharness.FunctionNetworkRequest(
			t.Context(), client, first.Address, http.MethodGet, "/readyz", "",
		)
		return requestErr == nil && code == http.StatusServiceUnavailable, nil
	})
	select {
	case <-first.Done():
		t.Fatalf("Core returned before handler completion: %v", first.Err())
	default:
	}
	unblock()
	select {
	case <-responseDone:
	case <-time.After(10 * time.Second):
		t.Fatal("HTTP invocation did not finish")
	}
	if invokeErr != nil || invokeStatus != http.StatusOK {
		t.Fatalf("draining invocation: %d %s %v", invokeStatus, invokeRaw, invokeErr)
	}
	completed := coreharness.DecodeNotification[adaptersapi.InvocationBody](t, invokeRaw)
	assertExactFunctionInvocation(t, completed)
	first.Stop(t)
	interruptedID := seedInterruptedFunctionInvocation(t, config.SQLitePath)
	second := coreharness.Start(t, config)
	t.Cleanup(func() { _ = session.Close() })
	// Session and function server deliberately remain alive: no re-registration.
	raw = coreharness.SuccessfulFunctionCoreRequest(t, client, second, http.MethodGet, path, "")
	after := coreharness.DecodeNotification[adaptersapi.FunctionBody](t, raw)
	if !after.Callable || after.CatalogRevision != function.CatalogRevision {
		t.Fatalf("restart catalog: %+v", after)
	}
	assertRecoveredFunctionInvocation(
		t,
		client,
		second,
		string(interruptedID),
		function.CatalogRevision,
		calls.Load(),
	)
	raw = coreharness.SuccessfulFunctionCoreRequest(
		t,
		client,
		second,
		http.MethodGet,
		"/v1/adapter-function-invocations/"+completed.ID,
		"",
	)
	assertExactFunctionInvocation(t, coreharness.DecodeNotification[adaptersapi.InvocationBody](t, raw))
	raw = coreharness.SuccessfulFunctionCoreRequest(
		t,
		client,
		second,
		http.MethodPost,
		path+"/invocations",
		body,
	)
	assertExactFunctionInvocation(t, coreharness.DecodeNotification[adaptersapi.InvocationBody](t, raw))
	if calls.Load() != 2 {
		t.Fatalf("handler calls = %d, want only explicit invocations", calls.Load())
	}
	if err = session.Close(); err != nil {
		t.Fatal(err)
	}
	second.Stop(t)
}

// assertRecoveredFunctionInvocation proves restart recorded a truthful unknown
// outcome for the synthetic interrupted admission without replaying it, while
// preserving its exact route, arguments, and backward diagnostic time.
func assertRecoveredFunctionInvocation(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	interruptedID, catalogRevision string,
	calls int32,
) {
	t.Helper()
	recovered := coreharness.DecodeNotification[adaptersapi.InvocationBody](
		t,
		coreharness.SuccessfulFunctionCoreRequest(
			t,
			client,
			core,
			http.MethodGet,
			"/v1/adapter-function-invocations/"+interruptedID,
			"",
		),
	)
	if recovered.ID != interruptedID || recovered.AdapterID != "restart-functions" ||
		recovered.FunctionKey != "inspect" || recovered.CatalogRevision != catalogRevision ||
		string(recovered.Arguments) != functionExactObject ||
		recovered.Status != "unknown" || recovered.ReasonCode != "core_restarted" ||
		recovered.CompletedAt == nil || len(recovered.Result) != 0 || calls != 1 {
		t.Fatalf("recovery replayed or lost evidence: %+v calls=%d", recovered, calls)
	}
	recoveredAt, err := time.Parse(time.RFC3339Nano, *recovered.CompletedAt)
	if err != nil {
		t.Fatal(err)
	}
	startedAt, err := time.Parse(time.RFC3339Nano, recovered.StartedAt)
	if err != nil || !recoveredAt.Before(startedAt) {
		t.Fatalf("restart did not preserve backward diagnostic time: %+v", recovered)
	}
}
