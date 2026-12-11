//go:build e2e

package devices_test

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"os"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no device journey reaches a model provider.
func TestMain(m *testing.M) {
	if err := os.Setenv("HEARTH_OPENAI_API_KEY", "test-model-api-key"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

func bindingEntityID(t *testing.T, binding adapter.Binding, key string) devices.EntityID {
	t.Helper()
	for _, entity := range binding.Entities {
		if entity.Key == key {
			entityID, err := devices.ParseEntityID(entity.EntityID)
			if err != nil {
				t.Fatal(err)
			}
			return entityID
		}
	}
	t.Fatalf("registration response omitted Entity key %q", key)
	return ""
}

func successfulFunctionCoreRequest(
	t *testing.T,
	client *http.Client,
	core *coreharness.Core,
	path string,
) []byte {
	t.Helper()
	status, raw, err := coreharness.FunctionNetworkRequest(t.Context(), client, core.Address, http.MethodGet, path, "")
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", http.MethodGet, path, status, raw, err)
	}
	return raw
}

// waitForAdapterRuntime polls the Adapter read until Core assigned the claimed
// runtime identity the command subject is scoped to.
func waitForAdapterRuntime(
	ctx context.Context,
	t *testing.T,
	httpAddress, adapterID string,
) string {
	t.Helper()
	var runtimeID string
	coreharness.Eventually(t, 10*time.Second, func() (bool, error) {
		response := sliceRequest(ctx, t, http.MethodGet, httpAddress, "/v1/adapters/"+adapterID, nil)
		defer response.Body.Close()
		if response.StatusCode != http.StatusOK {
			return false, nil
		}
		var body struct {
			Health struct {
				Runtime *struct {
					ID string `json:"id"`
				} `json:"runtime"`
			} `json:"health"`
		}
		if err := json.NewDecoder(response.Body).Decode(&body); err != nil {
			return false, err
		}
		if body.Health.Runtime == nil || body.Health.Runtime.ID == "" {
			return false, nil
		}
		runtimeID = body.Health.Runtime.ID
		return true, nil
	})
	if runtimeID == "" {
		t.Fatal("adapter never reported a runtime identity")
	}
	return runtimeID
}

// waitForCommandSubscription blocks until the Adapter's set Command subject has
// a subscriber, so the Run cannot race an unactivated command handler.
func waitForCommandSubscription(
	t *testing.T,
	server *natsserver.Server,
	adapterID, runtimeID, entityID string,
) {
	t.Helper()
	subject, err := natswire.CommandSubject(adapterID, runtimeID, entityID, "set")
	if err != nil {
		t.Fatal(err)
	}
	coreharness.Eventually(t, 10*time.Second, func() (bool, error) {
		subscriptions, subscriptionsErr := server.Subsz(&natsserver.SubszOptions{
			Subscriptions: true,
			Test:          subject,
		})
		if subscriptionsErr != nil {
			return false, subscriptionsErr
		}
		return subscriptions.Total > 0, nil
	})
}

func sliceRequest(
	ctx context.Context,
	t *testing.T,
	method, httpAddress, path string,
	body io.Reader,
) *http.Response {
	t.Helper()
	request, err := http.NewRequestWithContext(ctx, method, "http://"+httpAddress+path, body)
	if err != nil {
		t.Fatal(err)
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := coreharness.HTTPClient(t).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
}
