package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"bytes"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

const apiCommandID = devices.CommandID("cmd_01890f47-7a6b-7c4d-8e9f-0123456789ab")

func TestExecuteCommandRegistersOpenAPI(t *testing.T) {
	t.Parallel()
	_, openapi := testAPI(t, &stubDevices{})
	operation := openapi.OpenAPI().Paths["/v1/entities/{entity_id}/commands"].Post
	if operation == nil || operation.OperationID != "execute-entity-command" ||
		operation.Summary != "Execute an Entity Command" || len(operation.Tags) != 1 || operation.Tags[0] != "Entities" {
		t.Fatalf("POST operation = %#v", operation)
	}
	if _, ok := operation.Responses["422"]; !ok {
		t.Fatalf("POST operation is missing standard 422 response: %#v", operation.Responses)
	}
}

// TestCommandResultBodyMapsObservedOutcome proves the shared Command result
// mapping carries the decoded evidence for an observed outcome.
func TestCommandResultBodyMapsObservedOutcome(t *testing.T) {
	t.Parallel()
	observationID := apiObservationID
	value := devices.Value(`{"level":3}`)
	body, err := commandResultBody(devices.CommandResult{
		CommandID: apiCommandID, Outcome: devices.OutcomeObserved,
		ObservationID: &observationID, Value: &value,
	})
	if err != nil {
		t.Fatalf("commandResultBody error = %v", err)
	}
	if body.CommandID != string(apiCommandID) || body.Status != "satisfied" ||
		body.ObservationID == nil || *body.ObservationID != string(apiObservationID) || body.Value == nil {
		t.Fatalf("body = %#v", body)
	}
	decoded, ok := (*body.Value).(map[string]any)
	if !ok || decoded["level"] != json.Number("3") {
		t.Fatalf("decoded value = %#v", body.Value)
	}
}

// TestCommandResultBodyReportsUnrepresentableEvidence proves an observed result
// whose evidence cannot be represented reports the shared mapping failure, so
// each transport keeps its own internal-error rendering.
func TestCommandResultBodyReportsUnrepresentableEvidence(t *testing.T) {
	t.Parallel()
	observationID := apiObservationID
	valid := devices.Value(`true`)
	malformed := devices.Value(`{`)
	tests := []struct {
		name string
		id   *devices.ObservationID
		data *devices.Value
	}{
		{"missing evidence", nil, nil},
		{"missing observation ID", nil, &valid},
		{"missing value", &observationID, nil},
		{"malformed evidence", &observationID, &malformed},
	}
	for _, test := range tests {
		body, err := commandResultBody(devices.CommandResult{
			CommandID: apiCommandID, Outcome: devices.OutcomeObserved,
			ObservationID: test.id, Value: test.data,
		})
		if !errors.Is(err, errCommandResultMapping) {
			t.Errorf("%s error = %v, want errCommandResultMapping", test.name, err)
		}
		if body != (CommandResultBody{}) {
			t.Errorf("%s body = %#v, want the zero body", test.name, body)
		}
	}
}

func TestExecuteCommandHTTPRejectsReservedIdentityFields(t *testing.T) {
	t.Parallel()
	for _, field := range []string{"id", "command_id", "correlation_id"} {
		t.Run(field, func(t *testing.T) {
			t.Parallel()
			// An unexpected service call panics: identity fields are rejected at the HTTP boundary.
			router, api := testAPI(t, &stubDevices{})
			body := map[string]any{
				"operation": "set", "parameters": map[string]any{"value": true}, field: string(apiCommandID),
			}
			raw, err := json.Marshal(body)
			if err != nil {
				t.Fatal(err)
			}
			request := httptest.NewRequest(
				http.MethodPost, "/v1/entities/"+string(apiEntityID)+"/commands", bytes.NewReader(raw),
			)
			request.Header.Set("Content-Type", "application/json")
			response := httptest.NewRecorder()
			router.ServeHTTP(response, request)
			assertCommandResponse(t, api, response, commandExample{
				Status: http.StatusUnprocessableEntity,
				Body: map[string]any{
					"$schema": "https://example.com/schemas/ErrorModel.json",
					"title":   http.StatusText(http.StatusUnprocessableEntity),
					"status":  float64(http.StatusUnprocessableEntity),
					"detail":  "validation failed",
					"errors": []any{map[string]any{
						"location": "body." + field,
						"message":  "unexpected property",
						"value":    body,
					}},
				},
			})
		})
	}
}
