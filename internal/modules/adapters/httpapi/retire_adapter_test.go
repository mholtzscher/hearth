package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
)

func deleteRequest(handler http.Handler, path string) *httptest.ResponseRecorder {
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, httptest.NewRequest(http.MethodDelete, path, nil))
	return response
}

func TestRetireAdapterReturnsNoContent(t *testing.T) {
	t.Parallel()
	var retired []string
	stub := &stubAdapters{retireAdapter: func(_ context.Context, adapterID string) (time.Time, error) {
		retired = append(retired, adapterID)
		return time.Date(2026, 12, 5, 9, 30, 0, 0, time.UTC), nil
	}}
	router, openapi := testAPI(t, stub)
	response := deleteRequest(router, "/v1/adapters/homekit-pilot")
	if response.Code != http.StatusNoContent || response.Body.Len() != 0 {
		t.Fatalf("status = %d, body = %q", response.Code, response.Body.String())
	}
	if len(retired) != 1 || retired[0] != "homekit-pilot" {
		t.Fatalf("retired = %v", retired)
	}
	operation := openapi.OpenAPI().Paths["/v1/adapters/{adapter_id}"].Delete
	if operation == nil || operation.OperationID != "retire-adapter" || len(operation.Tags) != 1 ||
		operation.Tags[0] != "Adapters" {
		t.Fatalf("retire Adapter operation = %#v", operation)
	}
}

func TestRetireAdapterRejectsInvalidAdapterID(t *testing.T) {
	t.Parallel()
	stub := &stubAdapters{} // Any service call panics.
	router, _ := testAPI(t, stub)
	for _, adapterID := range []string{"Bad.Adapter", "UPPER", "-leading", strings.Repeat("a", 64)} {
		response := deleteRequest(router, "/v1/adapters/"+adapterID)
		if response.Code != http.StatusBadRequest {
			t.Fatalf("%q status = %d, body = %s", adapterID, response.Code, response.Body.String())
		}
	}
}

func TestRetireAdapterMapsNotFoundAndConflicts(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		err    error
		status int
		code   string
	}{
		{"not found", adapters.ErrAdapterNotFound, http.StatusNotFound, ""},
		{"online", adapters.ErrAdapterActive, http.StatusConflict, "adapter_online"},
		{"active error type", &adapters.AdapterActiveError{RetryAfter: time.Now()}, http.StatusConflict, "adapter_online"},
		{"owns devices", adapters.ErrAdapterOwnsDevices, http.StatusConflict, "adapter_owns_devices"},
		{"function running", adapters.ErrAdapterFunctionRunning, http.StatusConflict, "adapter_function_running"},
		{"unexpected", errors.New("SENSITIVE-database-path"), http.StatusInternalServerError, ""},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubAdapters{retireAdapter: func(context.Context, string) (time.Time, error) {
				return time.Time{}, fmt.Errorf("SENSITIVE-wrapper: %w", test.err)
			}}
			router, _ := testAPI(t, stub)
			response := deleteRequest(router, "/v1/adapters/bridge")
			if response.Code != test.status || strings.Contains(response.Body.String(), "SENSITIVE") {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			var body map[string]any
			if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			code, _ := body["code"].(string)
			if code != test.code || body["status"] != float64(test.status) {
				t.Fatalf("problem = %s, want code %q", response.Body.String(), test.code)
			}
		})
	}
}

func TestRetireAdapterConflictMatchesPublishedSchema(t *testing.T) {
	t.Parallel()
	for _, cause := range []error{
		adapters.ErrAdapterActive, adapters.ErrAdapterOwnsDevices, adapters.ErrAdapterFunctionRunning,
	} {
		t.Run(cause.Error(), func(t *testing.T) {
			t.Parallel()
			stub := &stubAdapters{retireAdapter: func(context.Context, string) (time.Time, error) {
				return time.Time{}, cause
			}}
			router, api := testAPI(t, stub)
			response := deleteRequest(router, "/v1/adapters/bridge")
			if response.Code != http.StatusConflict {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			assertAdapterProblemSchema(t, api, "/v1/adapters/{adapter_id}", "delete", response)
		})
	}
	_, api := testAPI(t, &stubAdapters{})
	operation := api.OpenAPI().Paths["/v1/adapters/{adapter_id}"].Delete
	var schema *huma.Schema
	if response := operation.Responses["409"]; response != nil && response.Content["application/problem+json"] != nil {
		schema = response.Content["application/problem+json"].Schema
	}
	if schema == nil || schema.Properties["code"] == nil || len(schema.Properties["code"].Enum) != 3 {
		t.Fatalf("published 409 schema = %#v, want a code enum of three values", schema)
	}
}
