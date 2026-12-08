//go:build integration || e2e

package simulator_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	natsserver "github.com/nats-io/nats-server/v2/server"
	"gopkg.in/yaml.v3"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/adapter/adaptertest/scripted"
	simulatorapp "github.com/mholtzscher/hearth/simulator/app"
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

// A closed completion signal is reusable by readiness, assertions and cleanup;
// err is written before close and read only after observing completion.
type functionCoreRun struct {
	address string
	stop    context.CancelFunc
	done    chan struct{}
	err     error
}

func startFunctionCore(t *testing.T, config hearthd.Config) *functionCoreRun {
	t.Helper()
	listener, listenErr := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if listenErr != nil {
		t.Fatal(listenErr)
	}
	t.Cleanup(func() { _ = listener.Close() })
	address := listener.Addr().String()
	config.HTTPAddr = address
	ctx, stop := context.WithCancel(t.Context())
	run := &functionCoreRun{address: address, stop: stop, done: make(chan struct{})}
	go func() {
		run.err = hearthd.RunOnListener(ctx, config, slog.New(slog.DiscardHandler), listener)
		close(run.done)
	}()
	t.Cleanup(func() { stop(); run.join(t) })
	client := newNonPoolingHTTPClient(t)
	waitForMatrixCondition(t, 15*time.Second, func() (bool, error) {
		select {
		case <-run.done:
			return false, errors.Join(errors.New("Core exited before readiness"), run.err)
		default:
		}
		request, requestErr := http.NewRequestWithContext(t.Context(), http.MethodGet,
			"http://"+address+"/readyz", nil)
		if requestErr != nil {
			return false, requestErr
		}
		response, responseErr := client.Do(request)
		if responseErr != nil {
			// Connection refusal is expected while Core is starting.
			return false, nil
		}
		defer response.Body.Close()
		_, _ = io.Copy(io.Discard, response.Body)
		return response.StatusCode == http.StatusOK, nil
	})
	return run
}

func (run *functionCoreRun) join(t *testing.T) {
	t.Helper()
	select {
	case <-run.done:
		if run.err != nil {
			t.Errorf("Core shutdown: %v", run.err)
		}
	case <-time.After(20 * time.Second):
		t.Error("Core did not join admitted function work")
	}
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

func functionNetworkRequest(
	ctx context.Context,
	client *http.Client,
	address, method, path, body string,
) (int, []byte, error) {
	request, err := http.NewRequestWithContext(ctx, method, "http://"+address+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	if body != "" {
		request.Header.Set("Content-Type", "application/json")
	}
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	raw, err := io.ReadAll(response.Body)
	return response.StatusCode, raw, err
}

func successfulFunctionCoreRequest(
	t *testing.T,
	client *http.Client,
	run *functionCoreRun,
	method, path, body string,
) []byte {
	t.Helper()
	status, raw, err := functionNetworkRequest(t.Context(), client, run.address, method, path, body)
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

// loadValidationSimulatorExample loads the checked-in multi-Adapter validation
// configuration with transport overrides for the test broker and control port.
func loadValidationSimulatorExample(t *testing.T) simulatorapp.Config {
	t.Helper()
	path := filepath.Join("..", "..", "..", "configs", "scripted.simulator.yaml")
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	var config simulatorapp.Config
	if err = yaml.Unmarshal(data, &config); err != nil {
		t.Fatal(err)
	}
	config.NATSURL = "nats://127.0.0.1:4222"
	config.ControlAddr = "127.0.0.1:8181"
	if err = config.Validate(); err != nil {
		t.Fatal(err)
	}
	return config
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
