package httpapi_test

import (
	"errors"
	"net/http"
	"testing"

	"github.com/santhosh-tekuri/jsonschema/v6"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	"github.com/mholtzscher/hearth/internal/modules/notifications"
)

// Transport distinguishes an invalid reference from an inability to check it.
func TestNotificationDestinationLookupHTTPErrorStatus(t *testing.T) {
	t.Parallel()
	for _, test := range []struct {
		name   string
		err    error
		status int
	}{
		{"missing destination", notifications.ErrDestinationNotFound, http.StatusBadRequest},
		{"storage outage", errors.New("storage unavailable"), http.StatusInternalServerError},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			stub := &apiNotifications{lookupErr: test.err}
			service := automations.NewService(
				&preconditionWriteTrap{test: t}, newAPIDevices(), automations.Dependencies{Notifications: stub},
			)
			client := newHTTPScenario(t, service)
			document := delayDocument(
				`{"id":"notify","kind":"notification","destination_id":"ndst_01980000-0000-7000-8000-000000000001","title":"","message":"Warning"}`,
			)
			response := performJSON(client.router, http.MethodPost, "/v1/automations", document)
			if test.status == http.StatusInternalServerError {
				assertServerHTTPProblem(t, client, http.MethodPost, "/v1/automations", response)
				return
			}
			if response.Code != test.status || decodeAutomationProblem(t, response).Code != "invalid_automation" {
				t.Fatalf("lookup status = %d, want %d: %s", response.Code, test.status, response.Body.String())
			}
		})
	}
}

func TestNotificationHTTPRejectsMixedCommandFields(t *testing.T) {
	t.Parallel()
	router := newHTTPScenario(t, nil).router
	document := delayDocument(
		`{"id":"route","kind":"if","conditions":{"id":"manual","kind":"not","child":{"id":"tick-match","kind":"trigger","trigger_ids":["tick"]}},"then":[{"id":"notify","kind":"notification","destination_id":"ndst_01980000-0000-7000-8000-000000000001","title":"Warning","message":"Static message","operation":"set"}]}`,
	)
	openapi := pageObject(t, restJSON(t, router, "/openapi.json"))
	schema := compileDelayContractSchema(t, openapi, "#/components/schemas/AutomationDefinition")
	if schema.Validate(exactJSONObject(t, document)) == nil {
		t.Fatal("discovery accepted mixed notification/Command")
	}
	response := performJSON(router, http.MethodPost, "/v1/automations", document)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("mixed leaf = %d: %s", response.Code, response.Body)
	}
}

// Discovery is an independent consumer contract: it must not advertise invented
// provider evidence or allow terminal Step status with missing/null completion.
func TestNotificationHistoryDiscoveryLifecycleShapes(t *testing.T) {
	t.Parallel()
	session := newHTTPScenario(t, nil)
	router := session.router
	tools := delayOperationContracts(t, session)
	openapi := pageObject(t, restJSON(t, router, "/openapi.json"))
	schemas := []*jsonschema.Schema{
		compileDelayContractSchema(
			t,
			openapi,
			"#/components/schemas/AutomationRunBody/$defs/history/$defs/notificationStepExecution",
		),
		compileDelayContractSchema(
			t,
			tools["get-automation-history-entry"].ResponseSchema,
			"#/$defs/history/$defs/notificationStepExecution",
		),
	}
	for _, test := range []struct {
		name, fields string
		valid        bool
	}{
		{"running", `"phase":"running","evidence":{}`, true},
		{"accepted", `"phase":"succeeded","completed_at":"2026-10-11T10:00:01Z","evidence":{"outcome":"accepted"}`, true},
		{"pre-attempt failure", `"phase":"failed","completed_at":"2026-10-11T10:00:01Z","evidence":{"reason_code":"notification_admission_closed"}`, true},
		{"interrupted", `"phase":"interrupted","completed_at":"2026-10-11T10:00:01Z","evidence":{"reason_code":"core_restarted"}`, true},
		{"running invents outcome", `"phase":"running","evidence":{"outcome":"accepted"}`, false},
		{"accepted without outcome", `"phase":"succeeded","completed_at":"2026-10-11T10:00:01Z","evidence":{}`, false},
		{"accepted unknown", `"phase":"succeeded","completed_at":"2026-10-11T10:00:01Z","evidence":{"outcome":"unknown","reason_code":"outcome_timeout"}`, false},
		{"failed accepted", `"phase":"failed","completed_at":"2026-10-11T10:00:01Z","evidence":{"outcome":"accepted","reason_code":"provider_error"}`, false},
		{"terminal missing completion", `"phase":"interrupted","evidence":{"reason_code":"core_restarted"}`, false},
		{"terminal null completion", `"phase":"interrupted","completed_at":null,"evidence":{"reason_code":"core_restarted"}`, false},
		{"interrupted invents provider evidence", `"phase":"interrupted","completed_at":"2026-10-11T10:00:01Z","evidence":{"outcome":"unknown","reason_code":"core_restarted"}`, false},
		{"provider failure lacks outcome", `"phase":"failed","completed_at":"2026-10-11T10:00:01Z","evidence":{"reason_code":"provider_error"}`, false},
		{"unknown wrong reason", `"phase":"failed","completed_at":"2026-10-11T10:00:01Z","evidence":{"outcome":"unknown","reason_code":"destination_unavailable"}`, false},
	} {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			body := exactJSONObject(
				t,
				`{"step_id":"notify","sequence":0,"kind":"notification","started_at":"2026-10-11T10:00:00Z",`+test.fields+`}`,
			)
			body["evidence"].(map[string]any)["attempt_id"] = "ntf_01980000-0000-7000-8000-000000000001"
			for _, schema := range schemas {
				if err := schema.Validate(body); (err == nil) != test.valid {
					t.Fatalf("valid=%v, schema error=%v", test.valid, err)
				}
			}
		})
	}
}
