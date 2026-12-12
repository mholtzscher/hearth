package httpapi //nolint:testpackage // Tests exercise package-private transport fixtures.

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"
)

func metadataRequest(handler http.Handler, method, path, body string) *httptest.ResponseRecorder {
	request := httptest.NewRequest(method, path, bytes.NewBufferString(body))
	request.Header.Set("Content-Type", mergePatchContentType)
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	return response
}

func TestNamingResponseSchemasRequireNullableOverrides(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	response := performRequest(router, "/openapi.json")
	if response.Code != http.StatusOK {
		t.Fatalf("OpenAPI = %d", response.Code)
	}
	var document struct {
		Components struct {
			Schemas map[string]json.RawMessage `json:"schemas"`
		} `json:"components"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &document); err != nil {
		t.Fatal(err)
	}
	for _, name := range []string{"EntityBody", "PairedEntityBody", "DeviceBody", "DeviceDetailBody"} {
		schema := decodeMetadataSchema(t, document.Components.Schemas[name])
		if !slices.Contains(schema.Required, "adapter_name") || !slices.Contains(schema.Required, "name_override") {
			t.Fatalf("%s required = %#v", name, schema.Required)
		}
		override := decodeMetadataSchema(t, schema.Properties["name_override"])
		var types []string
		if err := json.Unmarshal(override.Type, &types); err != nil {
			t.Fatal(err)
		}
		if !slices.Contains(types, "string") || !slices.Contains(types, "null") {
			t.Fatalf("%s name_override types = %#v", name, types)
		}
	}
}

func TestMetadataPatchRejectsMalformedBodiesBeforeDispatch(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	entityPath := "/v1/entities/" + string(apiEntityID)
	devicePath := "/v1/devices/" + string(apiDeviceID)
	for _, path := range []string{entityPath, devicePath} {
		for _, test := range []struct {
			body   string
			status int
		}{
			{`{"name_edit":{"override":"Old shape"}}`, 422},
			{`{"name_override":false}`, 422},
			{`{"name_override":{}}`, 422},
			{`{"NAME_OVERRIDE":null}`, 422},
			{`{"name":"Read only"}`, 422},
			{`{"adapter_name":"Read only"}`, 422},
			{`{"state":null}`, 422},
			{`{"unknown":true}`, 422},
			{`{"unknown":null}`, 422},
			{`{"$schema":null}`, 422},
			{`null`, 422}, {`[]`, 422}, {`"replacement"`, 422}, {`false`, 422},
			{`{"name_override":`, 400},
		} {
			response := metadataRequest(router, http.MethodPatch, path, test.body)
			if response.Code != test.status {
				t.Fatalf("%s %s = %d: %s", path, test.body, response.Code, response.Body.String())
			}
		}
	}
	for _, test := range []struct {
		body   string
		status int
	}{
		{`{"enabled":false,"name_edit":null}`, 422},
		{`{"ENABLED":false}`, 422},
	} {
		response := metadataRequest(router, http.MethodPatch, entityPath, test.body)
		if response.Code != test.status {
			t.Fatalf("malformed mixed patch = %d: %s", response.Code, response.Body.String())
		}
	}
	if response := metadataRequest(
		router,
		http.MethodPatch,
		devicePath,
		`{"enabled":false}`,
	); response.Code != 422 {
		t.Fatalf("Device enablement = %d: %s", response.Code, response.Body.String())
	}
}

func TestMetadataPatchRejectsMalformedDeviceIDBeforeDispatch(t *testing.T) {
	t.Parallel()
	router, _ := testAPI(t, &stubDevices{})
	response := metadataRequest(router, http.MethodPatch, "/v1/devices/bad", `{"name_override":null}`)
	var problem struct {
		Detail string `json:"detail"`
	}
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil || response.Code != http.StatusBadRequest ||
		problem.Detail != "device_id must be a canonical Hearth Device ID" {
		t.Fatalf("invalid Device ID = %d: %s, %v", response.Code, response.Body, err)
	}
}
