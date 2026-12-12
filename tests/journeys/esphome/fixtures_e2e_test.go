//go:build integration

package esphome_test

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
	"sync"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"
	natsserver "github.com/nats-io/nats-server/v2/server"

	"github.com/mholtzscher/hearth/internal/app/hearthd"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
	"github.com/mholtzscher/hearth/sdk/contracts/v1/natswire"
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

func startCoreNATSServer(t *testing.T) *natsserver.Server {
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

func successfulFunctionCoreRequest(
	t *testing.T,
	client *http.Client,
	run *functionCoreRun,
	path string,
) []byte {
	t.Helper()
	status, raw, err := functionNetworkRequest(t.Context(), client, run.address, http.MethodGet, path, "")
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", http.MethodGet, path, status, raw, err)
	}
	return raw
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
	response, err := newNonPoolingHTTPClient(t).Do(request)
	if err != nil {
		t.Fatal(err)
	}
	return response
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
	waitForMatrixCondition(t, 10*time.Second, func() (bool, error) {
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
	waitForMatrixCondition(t, 10*time.Second, func() (bool, error) {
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

func connectAutomationFunctionsMCP(t *testing.T, core *functionCoreRun) *mcp.ClientSession {
	t.Helper()
	client, err := mcp.NewClient(&mcp.Implementation{Name: "esphome-journey", Version: "1"}, nil).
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

// recordStore holds lifecycle records shared by a recorder and its With-derived
// handlers, so component scoping stays visible to assertions.
type recordStore struct {
	mutex   sync.Mutex
	records []slog.Record
}

// recordingHandler is a concurrency-safe slog handler for asserting structured
// lifecycle events emitted from background goroutines and NATS callbacks.
type recordingHandler struct {
	store    *recordStore
	minLevel slog.Level
	attrs    []slog.Attr
}

// withRecording groups a logger with its handler; With scoping is preserved
// on later records through the shared store.
func withRecording(level slog.Level) (*slog.Logger, *recordingHandler) {
	handler := &recordingHandler{store: &recordStore{}, minLevel: level}
	return slog.New(handler), handler
}

func (handler *recordingHandler) Enabled(_ context.Context, level slog.Level) bool {
	return level >= handler.minLevel
}

func (handler *recordingHandler) Handle(_ context.Context, record slog.Record) error {
	combined := slog.NewRecord(record.Time, record.Level, record.Message, record.PC)
	combined.AddAttrs(handler.attrs...)
	record.Attrs(func(attr slog.Attr) bool {
		combined.AddAttrs(attr)
		return true
	})
	handler.store.mutex.Lock()
	defer handler.store.mutex.Unlock()
	handler.store.records = append(handler.store.records, combined)
	return nil
}

func (handler *recordingHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	combined := append(append([]slog.Attr(nil), handler.attrs...), attrs...)
	return &recordingHandler{store: handler.store, minLevel: handler.minLevel, attrs: combined}
}

func (handler *recordingHandler) WithGroup(string) slog.Handler { return handler }

func (handler *recordingHandler) snapshot() []slog.Record {
	handler.store.mutex.Lock()
	defer handler.store.mutex.Unlock()
	return append([]slog.Record(nil), handler.store.records...)
}

func recordAttr(record slog.Record, key string) (slog.Value, bool) {
	var found slog.Value
	matched := false
	record.Attrs(func(attr slog.Attr) bool {
		if attr.Key == key {
			found = attr.Value
			matched = true
			return false
		}
		return true
	})
	return found, matched
}

func recordsWithEvent(records []slog.Record, event string) []slog.Record {
	var matched []slog.Record
	for _, record := range records {
		if value, ok := recordAttr(record, "event"); ok && value.String() == event {
			matched = append(matched, record)
		}
	}
	return matched
}

func readSliceBody(t *testing.T, response *http.Response) string {
	t.Helper()
	raw, err := io.ReadAll(response.Body)
	if err != nil {
		t.Fatal(err)
	}
	return string(raw)
}

func conditionsManualRun(
	ctx context.Context,
	t *testing.T,
	httpAddress, automationID, body string,
) *http.Response {
	t.Helper()
	return sliceRequest(ctx, t, http.MethodPost, httpAddress,
		"/v1/automations/"+automationID+"/runs", strings.NewReader(body))
}

func conditionsLocationRunID(t *testing.T, response *http.Response) string {
	t.Helper()
	location := response.Header.Get("Location")
	position := strings.LastIndexByte(location, '/')
	if position < 0 || position == len(location)-1 {
		t.Fatalf("manual admission Location = %q", location)
	}
	return location[position+1:]
}

func createBranchingAutomation(ctx context.Context, t *testing.T, address, definition string) string {
	t.Helper()
	response := sliceRequest(ctx, t, http.MethodPost, address, "/v1/automations", strings.NewReader(definition))
	defer response.Body.Close()
	if response.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d: %s", response.StatusCode, readSliceBody(t, response))
	}
	var record struct {
		ID string `json:"id"`
	}
	if err := json.NewDecoder(response.Body).Decode(&record); err != nil {
		t.Fatal(err)
	}
	return record.ID
}

type branchingHistoryRun struct {
	Status     string               `json:"status"`
	Executions []branchingExecution `json:"executions"`
}

type branchingExecution struct {
	StepID   string          `json:"step_id"`
	Kind     string          `json:"kind"`
	Phase    string          `json:"phase"`
	Evidence json.RawMessage `json:"evidence"`
}

type branchingEvidence struct {
	VerifiedCommandID *string `json:"verified_command_id"`
}

func readBranchingRun(t *testing.T, response *http.Response) branchingHistoryRun {
	t.Helper()
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		t.Fatalf("history = %d: %s", response.StatusCode, readSliceBody(t, response))
	}
	var entry struct {
		Kind string               `json:"kind"`
		Run  *branchingHistoryRun `json:"run"`
	}
	if err := json.NewDecoder(response.Body).Decode(&entry); err != nil {
		t.Fatal(err)
	}
	if entry.Kind != "run" || entry.Run == nil {
		t.Fatalf("history is not a Run: %#v", entry)
	}
	return *entry.Run
}

func requireVerifiedCommandLink(t *testing.T, executions []branchingExecution, stepID string) string {
	t.Helper()
	for _, execution := range executions {
		if execution.StepID != stepID {
			continue
		}
		var evidence branchingEvidence
		if err := json.Unmarshal(execution.Evidence, &evidence); err != nil {
			t.Fatalf("decode execution %q evidence: %v", stepID, err)
		}
		if execution.Kind != "command" || execution.Phase != "succeeded" || evidence.VerifiedCommandID == nil {
			t.Fatalf("command execution %q lacks a verified link: %#v", stepID, execution)
		}
		return *evidence.VerifiedCommandID
	}
	t.Fatalf("command execution %q not found", stepID)
	return ""
}
