package httpapi //nolint:testpackage // Exercises the registered handler through the module's test router.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/contracts/commands/v1"
	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

type commandExample struct {
	Status int            `json:"status"`
	Body   map[string]any `json:"body"`
}

func TestExecuteCommandHTTPOutcomes(t *testing.T) {
	t.Parallel()
	var examples map[string]commandExample
	if err := json.Unmarshal([]byte(commandsv1.Outcomes), &examples); err != nil {
		t.Fatal(err)
	}

	observationID, value := apiObservationID, devices.Value(`true`)
	recorded := func(cause error) error {
		return &devices.CommandExecutionError{CommandID: apiCommandID, Err: cause}
	}
	tests := map[string]struct {
		result devices.CommandResult
		err    error
	}{
		"satisfied": {result: devices.CommandResult{
			CommandID: apiCommandID, Outcome: devices.OutcomeObserved, ObservationID: &observationID, Value: &value,
		}},
		"dispatched": {result: devices.CommandResult{
			CommandID: apiCommandID, Outcome: devices.OutcomeDispatched,
		}},
		"disabled":         {err: recorded(devices.ErrEntityDisabled)},
		"admissionClosed":  {err: devices.ErrCommandUnavailable},
		"adapterUnhealthy": {err: recorded(adapters.ErrAdapterUnhealthy)},
		"unavailable":      {err: recorded(devices.ErrEntityUnavailable)},
		"rejected":         {err: recorded(devices.ErrUpstreamRejected)},
		"timeout":          {err: recorded(devices.ErrOutcomeTimeout)},
		"invalid":          {err: devices.ErrInvalidCommand},
		"notFound":         {err: devices.ErrEntityNotFound},
		"internal":         {err: recorded(errors.New("SQLite unavailable"))},
	}
	if len(examples) != len(tests) {
		t.Fatalf("got %d Command examples, want %d", len(examples), len(tests))
	}
	run := func(name, variant string, result devices.CommandResult, cause error) {
		t.Run(name+variant, func(t *testing.T) {
			t.Parallel()
			want := examples[name]
			operation, parameters := "set", `{"value":true}`
			if name == "dispatched" {
				operation, parameters = "trigger", `{"name":"blink"}`
			}
			router, api := testAPI(t, &stubDevices{executeCommand: func(
				_ context.Context, input devices.CommandInput,
			) (devices.CommandResult, error) {
				if input.ID != "" || input.CorrelationID != "" || input.EntityID != apiEntityID ||
					string(input.OperationName) != operation || string(input.Parameters) != parameters {
					t.Fatalf("unexpected Command input: %+v", input)
				}
				return result, cause
			}})
			body := `{"operation":"` + operation + `","parameters":` + parameters + `}`
			request := httptest.NewRequest(
				http.MethodPost, "/v1/entities/"+string(apiEntityID)+"/commands",
				strings.NewReader(body),
			)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)

			assertCommandResponse(t, api, response, want)
		})
	}
	for name, test := range tests {
		run(name, "", test.result, test.err)
	}
	run("internal", "/disabledWithoutRecord", devices.CommandResult{}, devices.ErrEntityDisabled)
	// A wrapped failure must keep its classification without exposing the Command ID.
	for _, name := range []string{"invalid", "notFound", "admissionClosed"} {
		run(name, "/wrapped", devices.CommandResult{}, recorded(tests[name].err))
	}
}

func assertCommandResponse(t *testing.T, api huma.API, response *httptest.ResponseRecorder, want commandExample) {
	t.Helper()
	media := "application/json"
	if want.Status >= 400 {
		media = "application/problem+json"
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if response.Code != want.Status || response.Header().Get("Content-Type") != media ||
		!reflect.DeepEqual(got, want.Body) {
		t.Fatalf("got %d %v %s, want %d %s %v", response.Code, response.Header(), response.Body,
			want.Status, media, want.Body)
	}
	if want.Status < 400 {
		return
	}
	schema := deviceErrorSchema(t, api, "/v1/entities/{entity_id}/commands", http.MethodPost, want.Status)
	if err := schema.Validate(got); err != nil {
		t.Fatal(err)
	}
	if want.Status == http.StatusConflict {
		if response.Header().Get("Link") != "" {
			t.Fatalf("unexpected disabled problem Link: %v", response.Header())
		}
		for field, value := range want.Body {
			delete(got, field)
			if err := schema.Validate(got); err == nil {
				t.Errorf("schema accepts missing %s", field)
			}
			got[field] = value
		}
	}
}
