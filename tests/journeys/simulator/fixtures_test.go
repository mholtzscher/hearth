//go:build integration || e2e

package simulator_test

import (
	"net"
	"os"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	simulatorapp "github.com/mholtzscher/hearth/simulator/app"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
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
	coreharness.Eventually(t, 10*time.Second, func() (bool, error) {
		conn, err := net.DialTimeout("tcp", addr, time.Second)
		if err != nil {
			return false, nil //nolint:nilerr // Refusal is the retry signal this helper waits out.
		}
		_ = conn.Close()
		return true, nil
	})
}
