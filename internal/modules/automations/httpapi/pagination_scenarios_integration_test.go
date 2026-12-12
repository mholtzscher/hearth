//go:build integration

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"slices"
	"strings"
	"testing"
)

func TestAutomationHTTPPagesInAscendingIDOrder(t *testing.T) {
	t.Parallel()
	router, _ := newAutomationHTTP(t, newAPIDevices())
	var created []string
	for index := range 3 {
		response := performJSON(router, http.MethodPost, "/v1/automations",
			strings.Replace(definitionDocument(t, 1), "Office light", fmt.Sprintf("Automation %d", 3-index), 1))
		if response.Code != http.StatusCreated {
			t.Fatalf("create %d status = %d: %s", index, response.Code, response.Body.String())
		}
		created = append(created, decodeAutomation(t, response).ID)
	}

	slices.Sort(created)
	path := "/v1/automations"
	assertPageIDs(t, router, path, created, false)
	cursor := assertPageIDs(t, router, path+"?limit=2", created[:2], true)
	assertPageIDs(t, router, path+"?limit=2&cursor="+cursor, created[2:], false)
}

func TestAutomationHTTPHistoryPagesNewestFirst(t *testing.T) {
	t.Parallel()
	router, service := newAutomationHTTP(t, newAPIDevices())
	created := decodeAutomation(t, performJSON(
		router, http.MethodPost, "/v1/automations", definitionDocument(t, 1),
	))

	var started []string
	for range 3 {
		response := performJSON(router, http.MethodPost, "/v1/automations/"+created.ID+"/runs", "")
		if response.Code != http.StatusAccepted {
			t.Fatalf("start run status = %d: %s", response.Code, response.Body.String())
		}
		var run AutomationRunBody
		if err := json.Unmarshal(response.Body.Bytes(), &run); err != nil {
			t.Fatalf("decode run body %s: %v", response.Body.String(), err)
		}
		waitForAPI(t, service, created.ID, run.ID)
		started = append(started, run.ID)
	}
	slices.Reverse(started)
	path := "/v1/automations/" + created.ID + "/history"
	assertPageIDs(t, router, path, started, false)
	first := assertPageIDs(t, router, path+"?limit=1", started[:1], true)
	second := assertPageIDs(t, router, path+"?limit=1&cursor="+first, started[1:2], true)
	assertPageIDs(t, router, path+"?limit=1&cursor="+second, started[2:], false)
}
