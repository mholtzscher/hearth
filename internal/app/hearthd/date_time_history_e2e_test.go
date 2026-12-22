//go:build integration

package hearthd //nolint:testpackage // Reuse the production Core lifecycle fixture.

import (
	"fmt"
	"net/http"
	"reflect"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
)

type dateTimeEvaluation struct {
	EvaluatedAt time.Time `json:"evaluated_at"`
	Result      string    `json:"result"`
	Nodes       []struct {
		ID            string `json:"id"`
		Kind          string `json:"kind"`
		Result        string `json:"result"`
		LocalTime     string `json:"local_time"`
		Timezone      string `json:"timezone"`
		OffsetSeconds int    `json:"offset_seconds"`
	} `json:"nodes"`
}

type dateTimeHistory struct {
	Status   string `json:"status"`
	Reason   string `json:"reason"`
	Decision struct {
		Mode       string             `json:"mode"`
		Evaluation dateTimeEvaluation `json:"evaluation"`
	} `json:"condition_decision"`
	Executions []struct {
		Kind     string `json:"kind"`
		Evidence struct {
			Evaluations []struct {
				Evaluation dateTimeEvaluation `json:"evaluation"`
			} `json:"evaluations"`
		} `json:"evidence"`
	} `json:"executions"`
}

func (entry dateTimeHistory) ifEvaluation(t *testing.T) dateTimeEvaluation {
	t.Helper()
	if entry.Status != "succeeded" || len(entry.Executions) != 1 || entry.Executions[0].Kind != "if" ||
		len(entry.Executions[0].Evidence.Evaluations) != 1 {
		t.Fatalf("expected one completed If decision: %+v", entry)
	}
	return entry.Executions[0].Evidence.Evaluations[0].Evaluation
}

func assertDateTimeReading(t *testing.T, evaluation dateTimeEvaluation, id, result, zone string, offset int) {
	t.Helper()
	if evaluation.EvaluatedAt.IsZero() || evaluation.Result != result || len(evaluation.Nodes) != 1 {
		t.Fatalf("expected %s evaluation for %s: %+v", result, id, evaluation)
	}
	node := evaluation.Nodes[0]
	local := evaluation.EvaluatedAt.UTC().Add(time.Duration(offset) * time.Second).Format("2006-01-02T15:04")
	if node.Kind != "date_time" || node.ID != id || node.Result != result ||
		node.Timezone != zone || node.OffsetSeconds != offset || node.LocalTime != local {
		t.Fatalf("expected %s=%s at %s in %s (%d): %+v", id, result, local, zone, offset, node)
	}
}

func TestDateTimeHistoryAcrossHouseholdTimezoneRestart(t *testing.T) {
	t.Parallel()
	const originalZone = "Asia/Kathmandu"
	const originalOffset = 20700
	broker := startLifecycleNATSServer(t)
	config := Config{
		HouseholdTimezone: originalZone,
		NATSURL:           broker.ClientURL(),
		SQLitePath:        dbtest.MigratedPath(t),
		Agent:             requiredAgentConfig(t),
	}
	first := startFunctionCore(t, config)
	client := newNonPoolingHTTPClient(t)
	const past = `{"id":"past","kind":"date_time","date":{"start":"2000-01-01","end":"2000-01-01"}}`
	const branch = `{"id":"route","kind":"if","conditions":%s,"then":[{"id":"wait","kind":"delay","duration_ms":1}]}`
	create := func(name, admission, predicate string) string {
		t.Helper()
		return createBranchingAutomation(t.Context(), t, first.address, fmt.Sprintf(
			`{"name":%q,"enabled":true,"triggers":[]%s,"steps":[%s]}`,
			name, admission, fmt.Sprintf(branch, predicate)))
	}
	runAutomation := create(
		"All year",
		`,"conditions":{"id":"year","kind":"date_time","annual":{"start":"01-01","end":"12-31"}}`,
		past,
	)
	skipAutomation := create("Past date", `,"conditions":`+past, `{"id":"never","kind":"expression","expr":"false"}`)
	legacyAutomation := create("Expression only", "", `{"id":"legacy","kind":"expression","expr":"false"}`)
	run := func(core *functionCoreRun, automationID string) string {
		t.Helper()
		id := reusableStart(t, core, automationID)
		waitForConditionsRunSucceeded(t.Context(), t, core.address, automationID, id)
		return id
	}
	runID := run(first, runAutomation)
	legacyID := run(first, legacyAutomation)
	blocked := conditionsManualRun(t.Context(), t, first.address, skipAutomation, "")
	if blocked.StatusCode != http.StatusConflict {
		defer blocked.Body.Close()
		t.Fatalf("expected blocked admission: %d %s", blocked.StatusCode, readSliceBody(t, blocked))
	}
	problem := decodeConditionsProblem(t, blocked)
	if problem.Code != "conditions_false" || problem.HistoryID == "" {
		t.Fatalf("expected conditions_false Skip: %+v", problem)
	}

	read := func(core *functionCoreRun, automationID, entryID, kind string) dateTimeHistory {
		t.Helper()
		raw := successfulFunctionCoreRequest(t, client, core, http.MethodGet,
			"/v1/automations/"+automationID+"/history/"+entryID, "")
		entry := decodeNotification[struct {
			Run  dateTimeHistory `json:"run"`
			Skip dateTimeHistory `json:"skip"`
		}](t, raw)
		if kind == "skip" {
			return entry.Skip
		}
		return entry.Run
	}
	before := read(first, runAutomation, runID, "run")
	skip := read(first, skipAutomation, problem.HistoryID, "skip")
	legacy := read(first, legacyAutomation, legacyID, "run")
	if before.Decision.Mode != "evaluated" || skip.Decision.Mode != "evaluated" || skip.Reason != "conditions_false" {
		t.Fatalf("unexpected admission decisions: %+v / %+v", before, skip)
	}
	assertDateTimeReading(t, before.Decision.Evaluation, "year", "true", originalZone, originalOffset)
	assertDateTimeReading(t, before.ifEvaluation(t), "past", "false", originalZone, originalOffset)
	assertDateTimeReading(t, skip.Decision.Evaluation, "past", "false", originalZone, originalOffset)
	old := legacy.ifEvaluation(t)
	if len(old.Nodes) != 1 || old.Nodes[0].Kind != "expression" || old.Result != "false" {
		t.Fatalf("legacy expression: %+v", old)
	}

	first.stop()
	first.join(t)
	config.HouseholdTimezone = "Pacific/Honolulu"
	second := startFunctionCore(t, config)
	mcp := connectAutomationFunctionsMCP(t, second)
	check := func(automationID, entryID, kind string, want dateTimeHistory) {
		t.Helper()
		if got := read(second, automationID, entryID, kind); !reflect.DeepEqual(got, want) {
			t.Fatalf("HTTP %s changed across restart: %+v, want %+v", entryID, got, want)
		}
		raw := automationFunctionsMCP(t, mcp, "get_automation_history_entry",
			fmt.Sprintf(`{"automation_id":%q,"entry_id":%q}`, automationID, entryID))
		if got := decodeNotification[dateTimeHistory](t, raw); !reflect.DeepEqual(got, want) {
			t.Fatalf("MCP %s changed across restart: %+v, want %+v", entryID, got, want)
		}
	}
	check(runAutomation, runID, "run", before)
	check(skipAutomation, problem.HistoryID, "skip", skip)
	check(legacyAutomation, legacyID, "run", legacy)

	fresh := read(second, runAutomation, run(second, runAutomation), "run")
	assertDateTimeReading(t, fresh.Decision.Evaluation, "year", "true", config.HouseholdTimezone, -36000)
	assertDateTimeReading(t, fresh.ifEvaluation(t), "past", "false", config.HouseholdTimezone, -36000)
}
