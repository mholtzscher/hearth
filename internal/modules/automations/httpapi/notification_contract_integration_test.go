//go:build integration

package httpapi_test

import (
	"fmt"
	"net/http"
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

func TestNotificationHTTPDefinitionAndHistoryContract(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		outcome notifications.Outcome
		reason  string
	}{
		{notifications.Accepted, ""}, {notifications.Rejected, "provider_rejected"},
		{notifications.NotSent, "destination_unavailable"}, {notifications.Unknown, "outcome_timeout"},
	} {
		t.Run(string(test.outcome), func(t *testing.T) {
			t.Parallel()
			destination, err := notifications.NewDestinationID()
			if err != nil {
				t.Fatal(err)
			}
			stub := &apiNotifications{destination: destination, outcome: test.outcome, reason: test.reason}
			service := newAutomationService(t, newAPIDevices(), automations.Dependencies{Notifications: stub})
			session := newHTTPScenario(t, service)
			router := session.router
			openapi := pageObject(t, restJSON(t, router, "/openapi.json"))
			leaf := fmt.Sprintf(
				`{"id":"notify","kind":"notification","destination_id":%q,"title":"Warning","message":"Static message"}`,
				destination,
			)
			document := delayDocument(
				`{"id":"route","kind":"if","conditions":{"id":"manual","kind":"not","child":{"id":"tick-match","kind":"trigger","trigger_ids":["tick"]}},"then":[` + leaf + `]}`,
			)
			request := func(method, path, payload string, status int) map[string]any {
				t.Helper()
				response := performJSON(router, method, path, payload)
				if response.Code != status {
					t.Fatalf("%s %s = %d, want %d: %s", method, path, response.Code, status, response.Body)
				}
				return exactJSONObject(t, response.Body.String())
			}
			body := request(http.MethodPost, "/v1/automations", document, http.StatusCreated)
			id := body["id"].(string)
			path := "/v1/automations/" + id
			body = request(http.MethodPut, path, `{"expected_revision":1,"definition":`+document+`}`, http.StatusOK)
			if canonicalJSON(t, body["definition"]) != canonicalJSON(t, exactJSONObject(t, document)) {
				t.Fatal("notification definition lost in replacement")
			}
			assertDelayHTTPMatches(t, router, "/v1/automations/"+id, body)
			assertDelaySchemaValid(
				t,
				compileDelayContractSchema(t, openapi, "#/components/schemas/AutomationBody"),
				body,
			)
			run := request(http.MethodPost, path+"/runs", "{}", http.StatusAccepted)
			if len(contractExecutionsOfKind(t, run["executions"].([]any), "notification")) != 0 {
				t.Fatalf("admission has notification execution = %v", run)
			}
			assertDelaySchemaValid(
				t,
				compileDelayContractSchema(t, openapi, "#/components/schemas/AutomationRunBody"),
				run,
			)
			runID := run["id"].(string)
			waitForAPI(t, service, id, runID)
			entry := request(http.MethodGet, path+"/history/"+runID, "", http.StatusOK)
			assertDelaySchemaValid(
				t,
				compileDelayContractSchema(t, openapi, "#/components/schemas/AutomationHistoryEntryBody"),
				entry,
			)
			stub.mu.Lock()
			attempt := stub.attempt
			stub.mu.Unlock()
			assertNotificationEvidence(t, entry["run"].(map[string]any), attempt.ID, test.outcome, test.reason)
		})
	}
}
