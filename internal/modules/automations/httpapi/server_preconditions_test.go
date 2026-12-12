package httpapi_test

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestAutomationHTTPServerPreconditionsAreInternal(t *testing.T) {
	t.Parallel()
	for _, missing := range []string{"devices", "notifications", "functions"} {
		for _, method := range []string{http.MethodPost, http.MethodPut} {
			t.Run(missing+"/"+method, func(t *testing.T) {
				t.Parallel()
				assertMissingValidationHTTP(t, missing, method)
			})
		}
	}
}

func assertMissingValidationHTTP(t *testing.T, missing, method string) {
	t.Helper()
	var validation automations.AutomationDevices = newAPIDevices()
	step := `{"id":"wait","kind":"delay","duration_ms":1}`
	switch missing {
	case "devices":
		validation = nil
	case "notifications":
		step = `{"id":"private-notify","kind":"notification","destination_id":"ndst_01980000-0000-7000-8000-000000000001","title":"","message":"private message"}`
	case "functions":
		step = `{"id":"private-function","kind":"function","adapter_id":"test-functions","function_key":"inspect","contract_fingerprint":"sha256-v1:` + strings.Repeat(
			"a",
			64,
		) + `","arguments":{}}`
	}
	definition := `{"name":"Private fixture","enabled":true,"triggers":[{"id":"tick","kind":"cron","expression":"* * * * *"}],"steps":[` + step + `]}`
	client := newHTTPScenario(
		t,
		automations.NewService(&preconditionWriteTrap{test: t}, validation, automations.Dependencies{}),
	)
	schemaPath := "/v1/automations"
	path, body := schemaPath, definition
	if method == http.MethodPut {
		schemaPath += "/{automation_id}"
		path += "/aut_01980000-0000-7000-8000-000000000001"
		body = `{"expected_revision":1,"definition":` + definition + `}`
	}
	response := performJSON(client.router, method, path, body)
	assertServerHTTPProblem(t, client, method, schemaPath, response)
}

type preconditionWriteTrap struct {
	automations.Repository

	test *testing.T
}

func (repo *preconditionWriteTrap) CreateAutomation(
	context.Context,
	automations.Definition,
) (automations.Record, error) {
	repo.test.Error("server precondition failure reached a definition write")
	return automations.Record{}, errors.New("unexpected definition write")
}

func (repo *preconditionWriteTrap) ReplaceAutomation(
	context.Context,
	automations.AutomationID,
	int64,
	automations.Definition,
) (automations.Record, error) {
	repo.test.Error("server precondition failure reached a definition write")
	return automations.Record{}, errors.New("unexpected definition write")
}

func assertServerHTTPProblem(
	t *testing.T, client *httpScenario, method, schemaPath string, response *httptest.ResponseRecorder,
) {
	t.Helper()
	raw := response.Body.Bytes()
	var problem map[string]any
	if err := json.Unmarshal(raw, &problem); err != nil {
		t.Fatal(err)
	}
	pointer := strings.ReplaceAll(schemaPath, "/", "~1")
	schema := compilePublishedSchema(t, runtimeOpenAPIMap(t, client.api),
		"https://hearth.invalid/openapi#/paths/"+pointer+"/"+strings.ToLower(method)+
			"/responses/500/content/application~1problem+json/schema")
	if err := schema.Validate(problem); err != nil {
		t.Fatalf("%s %s problem violates published 500 schema: %v; %s", method, schemaPath, err, raw)
	}
	want := map[string]any{
		"type":   "about:blank",
		"title":  "Internal Server Error",
		"status": float64(500),
		"code":   "internal_error",
		"detail": "internal error",
	}
	if _, present := problem["$schema"]; present {
		want["$schema"] = "https://example.com/schemas/AutomationProblemError.json"
	}
	if response.Code != http.StatusInternalServerError || !reflect.DeepEqual(problem, want) {
		t.Errorf("server precondition status=%d problem=%s, want safe 500/internal_error", response.Code, raw)
	}
}
