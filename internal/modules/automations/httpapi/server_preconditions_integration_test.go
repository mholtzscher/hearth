//go:build integration

package httpapi_test

import (
	"encoding/json"
	"fmt"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
)

func TestAutomationHTTPZeroCoreAdmissionTimeIsInternal(t *testing.T) {
	t.Parallel()
	database := openAutomationTestDatabase(t)
	repository := automationssqlite.NewAutomationRepository(
		database,
		automations.Dependencies{},
		automations.DiscardRunCompleted,
	)
	definition, err := automations.DecodeDefinition(json.RawMessage(definitionDocument(t, 1)))
	if err != nil {
		t.Fatal(err)
	}
	record, err := repository.CreateAutomation(t.Context(), definition)
	if err != nil {
		t.Fatal(err)
	}
	service := automations.NewService(
		repository,
		newAPIDevices(),
		automations.Dependencies{Now: func() time.Time { return time.Time{} }},
	)
	client := newHTTPScenario(t, service)
	response := performJSON(client.router, http.MethodPost, fmt.Sprintf("/v1/automations/%s/runs", record.ID), "{}")
	assertServerHTTPProblem(t, client, http.MethodPost, "/v1/automations/{automation_id}/runs", response)
	var count int
	if err = database.QueryRowContext(t.Context(), "SELECT count(*) FROM automation_history").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed precondition wrote %d history entries", count)
	}
}
