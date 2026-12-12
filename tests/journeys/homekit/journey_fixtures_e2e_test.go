//go:build integration

package homekit_test

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no journey reaches a model provider.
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

func decodeNotification[T any](t *testing.T, data []byte) T {
	t.Helper()
	var value T
	if err := json.Unmarshal(data, &value); err != nil {
		t.Fatal(err)
	}
	return value
}

func connectAutomationFunctionsMCP(t *testing.T, core *functionCoreRun) *mcp.ClientSession {
	t.Helper()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "automation-functions-journey", Version: "1"}, nil).
		Connect(t.Context(), &mcp.StreamableClientTransport{Endpoint: "http://" + core.address + "/mcp"}, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = client.Close() })
	return client
}

func automationFunctionsMCP(t *testing.T, client *mcp.ClientSession, name, arguments string) []byte {
	t.Helper()
	result, err := client.CallTool(t.Context(), &mcp.CallToolParams{Name: name, Arguments: json.RawMessage(arguments)})
	if err != nil {
		t.Fatalf("%s: %v", name, err)
	}
	if result == nil || result.IsError {
		t.Fatalf("%s: %+v", name, result)
	}
	// StructuredContent is decoded by the official client through float64. Text
	// contains the server's original JSON and is the exact-number public contract.
	for _, content := range result.Content {
		if text, ok := content.(*mcp.TextContent); ok && json.Valid([]byte(text.Text)) {
			return []byte(text.Text)
		}
	}
	t.Fatalf("%s returned no JSON text: %+v", name, result)
	return nil
}
