//go:build integration

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"maps"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strconv"
	"strings"
	"testing"

	automationsv1 "github.com/mholtzscher/hearth/contracts/automations/v1"
)

// Run the same edits as the household Storybook handlers against Core and SQLite.
func TestAutomationRevisionContract(t *testing.T) {
	t.Parallel()
	var examples struct {
		Definition map[string]any            `json:"definition"`
		Problems   map[string]map[string]any `json:"problems"`
		Steps      []revisionStep            `json:"steps"`
	}
	if err := json.Unmarshal(automationsv1.Revisions, &examples); err != nil {
		t.Fatal(err)
	}
	if len(examples.Steps) == 0 {
		t.Fatal("missing revision examples")
	}
	router, _ := newAutomationHTTP(t, newAPIDevices())
	document := restJSON(t, router, "/openapi.json")
	create := performJSON(router, http.MethodPost, "/v1/automations", canonicalJSON(t, examples.Definition))
	if create.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", create.Code, create.Body)
	}
	created := decodeAutomation(t, create)
	path := "/v1/automations/" + created.ID
	current := revisionRecord(t, create, created.ID, 1, examples.Definition)
	for i, step := range examples.Steps {
		definition := maps.Clone(examples.Definition)
		definition["name"] = step.Name
		target, body := step.request(t, path, definition)
		response := performJSON(router, step.Method, target, body)
		if response.Code != step.Status {
			t.Fatalf("step %d %s: got %d, want %d: %s", i, step.Method, response.Code, step.Status, response.Body)
		}
		switch step.Status {
		case http.StatusNoContent:
			if response.Body.Len() != 0 {
				t.Fatalf("delete body %q", response.Body)
			}
			read := performJSON(router, http.MethodGet, path, "")
			assertRevisionProblem(t, document, http.MethodGet, read, examples.Problems["notFound"])
			continue
		case http.StatusOK:
			current = revisionRecord(t, response, created.ID, step.Revision, definition)
		default:
			assertRevisionProblem(t, document, step.Method, response, examples.Problems[step.Problem])
		}
		got := restJSON(t, router, path)
		if canonicalJSON(t, got) != canonicalJSON(t, current) {
			t.Fatalf("step %d GET: got %v, want %v", i, got, current)
		}
	}
}

// Keep the entire record for subsequent GETs, including Step-specific fields.
func revisionRecord(
	t *testing.T, response *httptest.ResponseRecorder, id string, revision int, definition map[string]any,
) map[string]any {
	t.Helper()
	record := exactJSONObject(t, response.Body.String())
	if record["id"] != id || record["revision"] != json.Number(strconv.Itoa(revision)) ||
		canonicalJSON(t, record["definition"]) != canonicalJSON(t, definition) {
		t.Fatalf("unexpected revision %d record: %s, want definition %v", revision, response.Body, definition)
	}
	return record
}

func assertRevisionProblem(
	t *testing.T, document any, method string, response *httptest.ResponseRecorder, example map[string]any,
) {
	t.Helper()
	want := maps.Clone(example)
	if path, ok := want["$schema"].(string); ok {
		// Huma resolves the framework schema against httptest's request host.
		want["$schema"] = "https://example.com" + path
	}
	var got map[string]any
	if err := json.Unmarshal(response.Body.Bytes(), &got); err != nil {
		t.Fatal(err)
	}
	if response.Header().Get("Content-Type") != "application/problem+json" ||
		want["status"] != float64(response.Code) || canonicalJSON(t, got) != canonicalJSON(t, want) {
		t.Fatalf("%s: got %d %s, want %v", method, response.Code, response.Body, want)
	}
	location := fmt.Sprintf(
		"https://hearth.invalid/openapi#/paths/~1v1~1automations~1{automation_id}/"+
			"%s/responses/%d/content/application~1problem+json/schema",
		strings.ToLower(method),
		response.Code,
	)
	if err := compilePublishedSchema(t, document, location).Validate(got); err != nil {
		t.Fatalf("%s problem violates OpenAPI: %v", method, err)
	}
}

type revisionStep struct {
	Method           string `json:"method"`
	Name             string `json:"name"`
	ExpectedRevision any    `json:"expected_revision"`
	Status           int    `json:"status"`
	Problem          string `json:"problem"`
	Revision         int    `json:"revision"`
}

func (step revisionStep) request(t *testing.T, path string, definition map[string]any) (string, string) {
	t.Helper()
	switch step.Method {
	case http.MethodPut:
		envelope := map[string]any{"definition": definition}
		if step.ExpectedRevision != nil {
			envelope["expected_revision"] = step.ExpectedRevision
		}
		return path, canonicalJSON(t, envelope)
	case http.MethodDelete:
		if step.ExpectedRevision != nil {
			path += "?expected_revision=" + url.QueryEscape(fmt.Sprint(step.ExpectedRevision))
		}
	default:
		t.Fatalf("unknown contract method %q", step.Method)
	}
	return path, ""
}
