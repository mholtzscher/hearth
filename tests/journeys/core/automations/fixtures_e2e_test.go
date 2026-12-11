//go:build e2e

package automations_test

import (
	"context"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"os"
	"strings"
	"sync"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/sdk/adapter"
	contractsv1 "github.com/mholtzscher/hearth/sdk/contracts/v1"
	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

// TestMain supplies the synthetic model credential Core requires at startup;
// no automation journey reaches a model provider.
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

func postFactsCommand(
	ctx context.Context,
	client *http.Client,
	httpAddress string,
	entityID string,
	value bool,
) (int, []byte, error) {
	payload := fmt.Sprintf(`{"operation":"set","parameters":{"value":%t}}`, value)
	request, err := http.NewRequestWithContext(
		ctx, http.MethodPost,
		"http://"+httpAddress+"/v1/entities/"+entityID+"/commands",
		strings.NewReader(payload),
	)
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := client.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	body, err := io.ReadAll(response.Body)
	return response.StatusCode, body, err
}

func mustDeviceFactValidator(t *testing.T) *contractsv1.Validator {
	t.Helper()
	validator, err := contractsv1.Compile()
	if err != nil {
		t.Fatal(err)
	}
	return validator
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
