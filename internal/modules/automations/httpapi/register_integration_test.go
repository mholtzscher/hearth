//go:build integration

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/danielgtaylor/huma/v2"
	"github.com/danielgtaylor/huma/v2/adapters/humaecho"
	"github.com/labstack/echo/v5"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/httpapi"
	"github.com/mholtzscher/hearth/internal/modules/devices"
)

func newAutomationHTTP(t *testing.T, stub *apiDevices) (*echo.Echo, *automations.Service) {
	t.Helper()
	service := newAutomationService(t, stub)
	router := echo.New()
	openapi := humaecho.New(router, huma.DefaultConfig("Hearth", "1.0.0"))
	group := huma.NewGroup(openapi, "/v1")
	automationsapi.Register(group, service, nil)
	return router, service
}

func TestAutomationAPICreateAndReplaceDefinitions(t *testing.T) {
	t.Parallel()
	router, _ := newAutomationHTTP(t, newAPIDevices())

	create := performJSON(router, http.MethodPost, "/v1/automations", definitionDocument(t, 2))
	if create.Code != http.StatusCreated {
		t.Fatalf("create status = %d, body %s", create.Code, create.Body.String())
	}
	created := decodeAutomation(t, create)
	if created.Definition.Name != "Office light" || len(created.Definition.Steps) != 2 {
		t.Fatalf("created automation = %#v", created)
	}
	if location := create.Header().Get("Location"); location != "/v1/automations/"+created.ID {
		t.Fatalf("create Location = %q", location)
	}

	if response := performJSON(
		router, http.MethodGet, "/v1/automations/not-an-id", "",
	); response.Code != http.StatusBadRequest {
		t.Fatalf("malformed ID status = %d, want 400", response.Code)
	}
	if response := performJSON(
		router,
		http.MethodGet,
		"/v1/automations/aut_00000000-0000-7000-8000-000000000000",
		"",
	); response.Code != http.StatusNotFound {
		t.Fatalf("unknown ID status = %d, want 404", response.Code)
	}

	replacement := definitionDocument(t, 1)
	bare := performJSON(router, http.MethodPut, "/v1/automations/"+created.ID, replacement)
	if bare.Code != http.StatusBadRequest {
		t.Fatalf("bare definition replacement status = %d, want 400: %s", bare.Code, bare.Body.String())
	}
	unknownField := performJSON(router, http.MethodPut, "/v1/automations/"+created.ID,
		fmt.Sprintf(`{"expected_revision":1,"definition":%s,"unexpected":true}`, replacement))
	if unknownField.Code != http.StatusBadRequest {
		t.Fatalf("replace with unknown envelope field status = %d, want 400", unknownField.Code)
	}
	replaced := performJSON(router, http.MethodPut, "/v1/automations/"+created.ID,
		fmt.Sprintf(`{"expected_revision":1,"definition":%s}`, replacement))
	if replaced.Code != http.StatusOK {
		t.Fatalf("replace status = %d, body %s", replaced.Code, replaced.Body.String())
	}
	if updated := decodeAutomation(t, replaced); updated.Revision != 2 || len(updated.Definition.Steps) != 1 {
		t.Fatalf("replaced automation = %#v", updated)
	}
}

func TestAutomationAPISingleStageSequenceCRUDRoundTripsPredicates(t *testing.T) {
	t.Parallel()
	entity := func() devices.EntityID {
		id, err := devices.NewEntityID()
		if err != nil {
			t.Fatal(err)
		}
		return id
	}
	triggerEntity, actionEntity := entity(), entity()
	document := fmt.Sprintf(`{"name":"Held predicates","enabled":true,"triggers":[
		{"id":"light_on","kind":"sequence","stages":[{"entity_id":%q,"comparisons":[{"value_pointer":"","operator":"eq","operand":true}],"for_seconds":60}]},
		{"id":"warm","kind":"sequence","stages":[{"entity_id":%q,"comparisons":[{"value_pointer":"/temperature","operator":"gt","operand":21.5}],"for_seconds":3600}]}
	],"steps":[{"kind":"command", "id":"step","entity_id":%q,"operation":"set","parameters":{"value":true}}]}`,
		triggerEntity, triggerEntity, actionEntity)
	router, _ := newAutomationHTTP(t, newAPIDevices())
	createdResponse := performJSON(router, http.MethodPost, "/v1/automations", document)
	if createdResponse.Code != http.StatusCreated {
		t.Fatalf("create status %d: %s", createdResponse.Code, createdResponse.Body.String())
	}
	created := decodeAutomation(t, createdResponse)
	assertSingleStageSequences(t, created.Definition, "21.5")
	checkStored := func(threshold string) {
		t.Helper()
		getResponse := performJSON(router, http.MethodGet, "/v1/automations/"+created.ID, "")
		if getResponse.Code != http.StatusOK {
			t.Fatalf("get status %d: %s", getResponse.Code, getResponse.Body.String())
		}
		assertSingleStageSequences(t, decodeAutomation(t, getResponse).Definition, threshold)
	}
	checkStored("21.5")
	document = strings.Replace(document, `"operand":21.5`, `"operand":23.5`, 1)
	updatedResponse := performJSON(router, http.MethodPut, "/v1/automations/"+created.ID,
		fmt.Sprintf(`{"expected_revision":1,"definition":%s}`, document))
	if updatedResponse.Code != http.StatusOK {
		t.Fatalf("replace status %d: %s", updatedResponse.Code, updatedResponse.Body.String())
	}
	assertSingleStageSequences(t, decodeAutomation(t, updatedResponse).Definition, "23.5")
	checkStored("23.5")
}

// Manual start returns 202 with a history Location, 409 when busy, and 503 when closed.
func TestAutomationAPIManualRunGates(t *testing.T) {
	t.Parallel()
	stub := newAPIDevices()
	router, service := newAutomationHTTP(t, stub)

	create := performJSON(router, http.MethodPost, "/v1/automations", definitionDocument(t, 1))
	created := decodeAutomation(t, create)

	response := performJSON(router, http.MethodPost, "/v1/automations/"+created.ID+"/runs", "")
	if response.Code != http.StatusAccepted {
		t.Fatalf("manual run status = %d: %s", response.Code, response.Body.String())
	}
	var run AutomationRunBody
	if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	wantLocation := "/v1/automations/" + created.ID + "/history/" + run.ID
	if location := response.Header().Get("Location"); location != wantLocation {
		t.Fatalf("run Location = %q, want %q", location, wantLocation)
	}
	waitForAPI(t, service, created.ID, run.ID)

	if response = performJSON(
		router, http.MethodGet, "/v1/automations/"+created.ID+"/history/"+run.ID, "",
	); response.Code != http.StatusOK {
		t.Fatalf("history entry status = %d: %s", response.Code, response.Body.String())
	}

	// A running Run makes the next manual start busy.
	gate := make(chan struct{})
	release := sync.OnceFunc(func() { close(gate) })
	defer release()
	started := make(chan struct{})
	var once sync.Once
	stub.block = gate
	stub.onExecute = func(devices.CommandInput) { once.Do(func() { close(started) }) }
	if response = performJSON(
		router,
		http.MethodPost,
		"/v1/automations/"+created.ID+"/runs",
		"",
	); response.Code != http.StatusAccepted {
		t.Fatalf("second manual run status = %d: %s", response.Code, response.Body.String())
	}
	if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	select {
	case <-started:
	case <-time.After(5 * time.Second):
		t.Fatal("second manual Run did not dispatch a Command")
	}
	if response = performJSON(
		router,
		http.MethodPost,
		"/v1/automations/"+created.ID+"/runs",
		"",
	); response.Code != http.StatusConflict {
		t.Fatalf("busy manual run status = %d, want 409: %s", response.Code, response.Body.String())
	}
	service.StopAdmission()
	if response = performJSON(
		router,
		http.MethodPost,
		"/v1/automations/"+created.ID+"/runs",
		"",
	); response.Code != http.StatusServiceUnavailable {
		t.Fatalf("closed admission status = %d, want 503: %s", response.Code, response.Body.String())
	}
	release()
	waitForAPI(t, service, created.ID, run.ID)
}

// Deleted Automations retain queryable history; a mismatched parent must return 404.
func TestAutomationAPIHistoryRemainsQueryableAfterDeletion(t *testing.T) {
	t.Parallel()
	router, service := newAutomationHTTP(t, newAPIDevices())
	created := decodeAutomation(t, performJSON(router, http.MethodPost, "/v1/automations", definitionDocument(t, 1)))

	runResponse := performJSON(router, http.MethodPost, "/v1/automations/"+created.ID+"/runs", "")
	var run AutomationRunBody
	if err := json.Unmarshal(runResponse.Body.Bytes(), &run); err != nil {
		t.Fatal(err)
	}
	waitForAPI(t, service, created.ID, run.ID)
	if response := performJSON(
		router, http.MethodDelete, "/v1/automations/"+created.ID+"?expected_revision=1", "",
	); response.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d", response.Code)
	}
	history := performJSON(router, http.MethodGet, "/v1/automations/"+created.ID+"/history", "")
	if history.Code != http.StatusOK {
		t.Fatalf("history after deletion status = %d: %s", history.Code, history.Body.String())
	}
	var body AutomationHistoryCollectionBody
	if err := json.Unmarshal(history.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 1 || body.Items[0].Status != string(automations.RunSucceeded) {
		t.Fatalf("retained history = %#v", body.Items)
	}
	if response := performJSON(
		router, http.MethodGet, "/v1/automations/"+created.ID+"/history/"+run.ID, "",
	); response.Code != http.StatusOK {
		t.Fatalf("retained entry status = %d", response.Code)
	}
	other := decodeAutomation(t, performJSON(router, http.MethodPost, "/v1/automations", definitionDocument(t, 1)))
	if response := performJSON(
		router, http.MethodGet, "/v1/automations/"+other.ID+"/history/"+run.ID, "",
	); response.Code != http.StatusNotFound {
		t.Fatalf("parent mismatch status = %d, want 404", response.Code)
	}
}
