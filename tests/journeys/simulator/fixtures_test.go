//go:build integration

package simulator_test

import (
	"encoding/json"
	"net"
	"net/http"
	"os"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	simulatorapp "github.com/mholtzscher/hearth/simulator/app"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

const (
	sessionFailureWait  = 5 * time.Second
	functionExactObject = `{"sequence":9007199254740993,"tiny":1e-10000,"zero":0e10000}`
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no simulator journey reaches a model provider.
func TestMain(m *testing.M) {
	if err := os.Setenv("HEARTH_OPENAI_API_KEY", "test-model-api-key"); err != nil {
		os.Exit(1)
	}
	os.Exit(m.Run())
}

// requiredAgentConfig returns the agent's default non-secret settings.
func requiredAgentConfig(t *testing.T) hearthd.AgentConfig {
	t.Helper()
	return hearthd.NormalizeConfig(hearthd.Config{}).Agent
}

func startLifecycleNATSServer(t *testing.T) *natsserver.Server {
	t.Helper()
	return natstest.StartServer(t)
}

func newNonPoolingHTTPClient(t *testing.T) *http.Client {
	t.Helper()
	transport := &http.Transport{DisableKeepAlives: true}
	t.Cleanup(transport.CloseIdleConnections)
	return &http.Client{Transport: transport}
}

func waitForMatrixCondition(t *testing.T, timeout time.Duration, condition func() (bool, error)) {
	t.Helper()
	deadline := time.Now().Add(timeout)
	for time.Now().Before(deadline) {
		matched, err := condition()
		if err != nil {
			t.Fatal(err)
		}
		if matched {
			return
		}
		time.Sleep(10 * time.Millisecond)
	}
	matched, err := condition()
	if err != nil {
		t.Fatal(err)
	}
	if !matched {
		t.Fatal("timed out waiting for condition")
	}
}

func successfulFunctionCoreRequest(
	t *testing.T,
	client *http.Client,
	coreAddr string,
	method, path, body string,
) []byte {
	t.Helper()
	status, raw, err := coretest.Request(t.Context(), client, coreAddr, method, path, body)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", method, path, status, raw, err)
	}
	return raw
}

func decodeNotification[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func freeSimulatorControlAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	return address
}

func freeLoopbackAddr(t *testing.T) string {
	t.Helper()
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if closeErr := listener.Close(); closeErr != nil {
		t.Fatal(closeErr)
	}
	return address
}

// scriptedConfig builds one scripted power Device for app lifecycle journeys.
func scriptedConfig() simulatorapp.Config {
	return simulatorapp.Config{
		NATSURL: "nats://127.0.0.1:4222",
		Adapters: []simulatorapp.ScriptedAdapterConfig{{AdapterID: "simulator", Devices: []scripted.DeviceSpec{{
			BindingKey: "simulated-light",
			Name:       "Simulated light",
			Kind:       "light",
			Entities: []scripted.EntitySpec{{
				Key:  "power",
				Name: "Power",
				Type: "hearth.power/v1",
				Support: map[string]any{
					"state":      map[string]any{},
					"operations": map[string]any{"set": map[string]any{}},
				},
				Initial: true,
			}},
		}}}},
	}
}

// waitForControlListening waits until the loopback control listener accepts a
// connection, then closes it. It observes the app's readiness barrier.
func waitForControlListening(t *testing.T, addr string) {
	t.Helper()
	waitForMatrixCondition(t, 10*time.Second, func() (bool, error) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return false, nil //nolint:nilerr // Refusal is the retry signal this helper waits out.
		}
		_ = conn.Close()
		return true, nil
	})
}
