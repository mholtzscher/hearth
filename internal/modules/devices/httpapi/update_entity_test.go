package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/danielgtaylor/huma/v2"

	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func TestPatchEntitySetsEnablementAndReturnsCompleteEntity(t *testing.T) {
	t.Parallel()
	var gotID devices.EntityID
	var gotEnabled bool
	stub := &stubDevices{patchEntity: func(
		_ context.Context,
		entityID devices.EntityID,
		patch devices.EntityPatch,
	) (devices.EntityWithState, error) {
		if patch.Enabled == nil || patch.NameEdit != nil || patch.AreaEdit != nil || patch.TagEdit != nil {
			t.Fatalf("expected only enablement, got %#v", patch)
		}
		gotID = entityID
		gotEnabled = *patch.Enabled
		view := apiEntityWithState(nil)
		view.Entity.Enabled = *patch.Enabled
		return view, nil
	}}
	router, openapi := testAPI(t, stub)
	response := patchEntityRequest(router, string(apiEntityID), `{"enabled":false}`)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var raw map[string]json.RawMessage
	if err := json.Unmarshal(response.Body.Bytes(), &raw); err != nil || string(raw["enabled"]) != "false" {
		t.Fatalf("expected explicit enabled:false, got %s, %v", response.Body, err)
	}
	var body EntityBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if gotID != apiEntityID || gotEnabled || body.ID != string(apiEntityID) || body.Enabled ||
		body.AdapterID != "simulator" || body.Availability.Status != "available" {
		t.Fatalf("mutation = (%q, %t), body = %#v", gotID, gotEnabled, body)
	}
	operation := openapi.OpenAPI().Paths["/v1/entities/{entity_id}"].Patch
	if operation == nil || operation.OperationID != "update-entity" || operation.Summary != "Update an Entity" {
		t.Fatalf("PATCH operation = %#v", operation)
	}
}

func TestPatchEntityUsesHumaStructuralValidation(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	for _, test := range []struct {
		body   string
		status int
	}{
		{`{"enabled":null}`, http.StatusUnprocessableEntity},
		{`{"enabled":"false"}`, http.StatusUnprocessableEntity},
		{`{"enabled":false,"extra":true}`, http.StatusUnprocessableEntity},
	} {
		response := patchEntityRequest(router, string(apiEntityID), test.body)
		if response.Code != test.status {
			t.Fatalf("body %s: status = %d, response = %s", test.body, response.Code, response.Body.String())
		}
		var problem huma.ErrorModel
		if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
			t.Fatal(err)
		}
		if problem.Status != test.status {
			t.Fatalf("body %s: problem = %#v", test.body, problem)
		}
	}
}

func TestPatchEntityMapsDomainErrors(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		id     string
		err    error
		status int
		detail string
	}{
		{"invalid ID", "bad", nil, http.StatusBadRequest, "entity_id must be a canonical Hearth Entity ID"},
		{"unknown Entity", string(apiEntityID), devices.ErrEntityNotFound, http.StatusNotFound, "entity not found"},
		{"internal", string(apiEntityID), errors.New("SQLite unavailable"), http.StatusInternalServerError, "internal error"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stub := &stubDevices{}
			if test.id == string(apiEntityID) {
				stub.patchEntity = func(context.Context, devices.EntityID, devices.EntityPatch) (devices.EntityWithState, error) {
					return devices.EntityWithState{}, test.err
				}
			}
			router, _ := testAPI(t, stub)
			response := patchEntityRequest(router, test.id, `{"enabled":true}`)
			if response.Code != test.status {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			var problem huma.ErrorModel
			if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
				t.Fatal(err)
			}
			if problem.Detail != test.detail {
				t.Fatalf("problem = %#v", problem)
			}
		})
	}
}

func patchEntityRequest(handler http.Handler, entityID, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(http.MethodPatch, "/v1/entities/"+entityID, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", mergePatchContentType)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}
