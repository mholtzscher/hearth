//go:build integration

package sqlite_test

import (
	"testing"

	"github.com/mholtzscher/hearth/internal/modules/automations"
)

func TestHistorySummaryValidatesColumnsWithoutDecodingDecision(t *testing.T) {
	t.Parallel()
	database := openAutomationDatabase(t)
	repository := newAutomationRepository(t, database)
	automationID, runID := newAutomationIDString(t), newRunIDString(t)
	insertDefinitionRevision(t, database, automationID, 1, `{"name":"unreadable snapshot"}`)
	mustExec(t, database, insertSummaryRunSQL,
		runID, automationID, migrationTimestamp,
		newFactIDString(t), string(newEntityID(t)), newObservationIDString(t), migrationTimestamp,
		1, "device_fact", migrationTimestamp, migrationTimestamp,
		`{"unreadable":"decision"}`,
	)
	params := automations.ListHistoryParams{AutomationID: automations.AutomationID(automationID), Limit: 10}
	page, err := repository.ListHistory(t.Context(), params)
	if err != nil || len(page.Items) != 1 {
		t.Fatalf("summary decoded a full document: %+v, %v", page, err)
	}
	if _, valid := page.Items[0].ConditionSummary.(automations.NotConfiguredSummary); !valid {
		t.Fatalf("summary = %#v, want not_configured", page.Items[0].ConditionSummary)
	}
	if page.Items[0].ID != runID ||
		page.Items[0].Body != (automations.RunHistorySummary{Status: automations.RunSucceeded}) {
		t.Fatalf("retained Run summary = %#v", page.Items[0])
	}
	if _, err = repository.GetHistoryEntry(t.Context(), params.AutomationID, runID); !isStoredCorruption(err) {
		t.Fatalf("malformed detail error = %v", err)
	}
}
