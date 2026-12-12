//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/automations"
	automationssqlite "github.com/mholtzscher/hearth/internal/modules/automations/sqlite"
)

func TestAutomationMCPZeroCoreAdmissionTimeIsInternal(t *testing.T) {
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
	session := connectAutomationMCP(t, service)
	assertServerMCPFailure(
		t,
		callAutomationTool(t, session, "start_automation_run", map[string]any{"automation_id": string(record.ID)}),
	)
	var count int
	if err = database.QueryRowContext(t.Context(), "SELECT count(*) FROM automation_history").Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 0 {
		t.Fatalf("failed precondition wrote %d history entries", count)
	}
}
