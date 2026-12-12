package httpapi_test

import (
	"encoding/json"
	"net/http"
	"slices"
	"strings"
	"testing"

	"github.com/danielgtaylor/huma/v2"
)

// OpenAPI must document PUT's strict {expected_revision, definition} envelope
// while create continues to accept a bare definition.
func TestAutomationAPIReplacementRequestEnvelopeDocument(t *testing.T) {
	t.Parallel()
	openapi := newHTTPScenario(t, nil).api
	document := openAutomationAPIDocument(t, openapi)

	replaceRef := requestBodyRef(t, document, "/v1/automations/{automation_id}", "put")
	if replaceRef != "#/components/schemas/AutomationReplacement" {
		t.Fatalf("replacement request body schema = %q, want the replacement envelope", replaceRef)
	}
	createRef := requestBodyRef(t, document, "/v1/automations", "post")
	if createRef != "#/components/schemas/AutomationDefinition" {
		t.Fatalf("create request body schema = %q, want AutomationDefinition", createRef)
	}
	assertReplacementEnvelopeSchema(t, document.Components.Schemas["AutomationReplacement"])
}

// OpenAPI must preserve operation IDs and tags without exposing reserved Command identities.
func TestAutomationAPIOperationIDsAndTags(t *testing.T) {
	t.Parallel()
	openapi := newHTTPScenario(t, nil).api
	const collection = "/v1/automations"
	const item = collection + "/{automation_id}"
	document := runtimeOpenAPIMap(t, openapi)
	paths := document["paths"].(map[string]any)
	for _, want := range []struct {
		method, path, id string
	}{
		{"post", collection, "create-automation"},
		{"get", collection, "list-automations"},
		{"get", item, "get-automation"},
		{"put", item, "replace-automation"},
		{"delete", item, "delete-automation"},
		{"post", item + "/runs", "start-automation-run"},
		{"get", item + "/history", "list-automation-history"},
		{"get", item + "/history/{entry_id}", "get-automation-history-entry"},
	} {
		path := pageObject(t, paths[want.path])
		operation := pageObject(t, path[want.method])
		tags, _ := operation["tags"].([]any)
		if operation["operationId"] != want.id || len(tags) != 1 || tags[0] != "Automations" {
			t.Fatalf("%s %s: operationId=%v tags=%v, want %s [Automations]",
				want.method, want.path, operation["operationId"], tags, want.id)
		}
	}
	definition, found := openapi.OpenAPI().Components.Schemas.Map()["AutomationDefinition"]
	if !found {
		t.Fatal("AutomationDefinition component is not published")
	}
	if definition.Extensions["additionalProperties"] != false {
		t.Fatalf("definition component is not strict: %#v", definition.Extensions["additionalProperties"])
	}
	runSchema := compilePublishedSchema(
		t,
		document,
		"https://hearth.invalid/openapi#/components/schemas/AutomationRunBody",
	)
	runProperties := publishedSchemaProperties(runSchema)
	if _, hasExecutions := runProperties["executions"]; !hasExecutions {
		t.Fatal("Run schema is missing unified executions")
	}
	if _, hasLegacySteps := runProperties["steps"]; hasLegacySteps {
		t.Fatal("Run schema still exposes legacy steps")
	}
	if !slices.Contains(runSchema.Ref.Required, "executions") {
		t.Fatal("Run schema does not require executions")
	}
}

// Invalid requests must be rejected before calling the service.
func TestAutomationAPIRejectsInvalidDefinitions(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, nil).router
	valid := definitionDocument(t, 1)
	for _, test := range []struct {
		name, body, code, path string
	}{
		{"unknown field", strings.Replace(valid, `{`, `{"extra":1,`, 1), "unknown_property", ""},
		{"omitted enabled", strings.Replace(valid, `"enabled": true,`, "", 1), "missing_property", "/enabled"},
		{"event field on observation", strings.Replace(valid, `"id":"warm"`, `"id":"warm","event_name":"press"`, 1),
			"unknown_property", "/triggers/0"},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			response := performJSON(router, http.MethodPost, "/v1/automations", test.body)
			problem := exactJSONObject(t, response.Body.String())
			diagnostics, _ := problem["diagnostics"].([]any)
			if response.Code != http.StatusBadRequest || problem["code"] != "invalid_automation" ||
				len(diagnostics) != 1 {
				t.Fatalf("create status = %d, problem = %s", response.Code, response.Body)
			}
			issue := pageObject(t, diagnostics[0])
			if issue["code"] != test.code || issue["path"] != test.path {
				t.Fatalf("diagnostic = %v, want %s at %q", issue, test.code, test.path)
			}
		})
	}
	response := performJSON(router, http.MethodPost, "/v1/automations", strings.TrimSuffix(valid, "}"))
	var problem huma.ErrorModel
	if err := json.Unmarshal(response.Body.Bytes(), &problem); err != nil {
		t.Fatal(err)
	}
	if response.Code != http.StatusUnprocessableEntity || len(problem.Errors) != 1 ||
		problem.Errors[0].Message != "unexpected end of JSON input" {
		t.Fatalf("invalid JSON status = %d, problem = %s", response.Code, response.Body)
	}
}

func TestAutomationHTTPInvalidCursors(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, nil).router
	const id = "aut_01890f47-7a6b-7c4d-8e9f-0123456789ab"
	for _, test := range []struct {
		route, detail string
	}{
		{"/v1/automations?cursor=not-a-cursor", "automation cursor is invalid"},
		{"/v1/automations/" + id + "/history?cursor=not-a-cursor", "history cursor is invalid"},
	} {
		response := performJSON(router, http.MethodGet, test.route, "")
		problem := decodeAutomationProblem(t, response)
		if response.Code != http.StatusBadRequest || problem.Code != "invalid_cursor" || problem.Detail != test.detail {
			t.Fatalf("GET %s status = %d, problem = %s, want invalid_cursor with %q",
				test.route, response.Code, response.Body, test.detail)
		}
	}
}
