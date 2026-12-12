//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"fmt"
	"slices"
	"testing"
)

func TestAutomationAndHistorySummaryPagination(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)
	var ids []string
	for i := range 3 {
		document := definitionArguments(t, definitionDocument(t, 1))
		document["name"] = fmt.Sprintf("Automation %d", i)
		created := exactToolBody(
			t,
			callAutomationTool(t, session, "create_automation", map[string]any{"definition": document}),
		)
		ids = append(ids, created["automation_id"].(string))
	}
	page := exactToolBody(t, callAutomationTool(t, session, "list_automations", map[string]any{}))
	if len(page["items"].([]any)) != 3 {
		t.Fatalf("default page = %v", page)
	}
	var walked []string
	cursor := ""
	for index, size := range []int{2, 1} {
		args := map[string]any{"limit": 2}
		if cursor != "" {
			args["cursor"] = cursor
		}
		page = exactToolBody(t, callAutomationTool(t, session, "list_automations", args))
		items := page["items"].([]any)
		if len(items) != size {
			t.Fatalf("page %d = %v, want %d items", index, page, size)
		}
		for _, raw := range items {
			item := raw.(map[string]any)
			assertMembers(t, item, "automation_id", "name", "enabled", "revision")
			walked = append(walked, item["automation_id"].(string))
		}
		cursor = assertSummaryCursor(t, page, cursor, index == 0)
	}
	if !slices.Equal(walked, ids) {
		t.Fatalf("pages = %v, want %v", walked, ids)
	}
}

func TestHistorySummaryPagination(t *testing.T) {
	t.Parallel()
	service := newAutomationService(t, newAPIDevices())
	session := connectAutomationMCP(t, service)
	created := exactToolBody(
		t,
		callAutomationTool(
			t,
			session,
			"create_automation",
			map[string]any{"definition": definitionArguments(t, definitionDocument(t, 1))},
		),
	)
	id := created["automation_id"].(string)
	var runs []string
	for range 3 {
		started := exactToolBody(
			t,
			callAutomationTool(t, session, "start_automation_run", map[string]any{"automation_id": id}),
		)
		runID := started["run_id"].(string)
		waitForAPI(t, service, id, runID)
		runs = append(runs, runID)
	}
	slices.Reverse(runs)
	var cursor string
	for index, runID := range runs {
		args := map[string]any{"automation_id": id, "limit": 1}
		if cursor != "" {
			args["cursor"] = cursor
		}
		page := exactToolBody(t, callAutomationTool(t, session, "list_automation_history", args))
		items := page["items"].([]any)
		if len(items) != 1 {
			t.Fatalf("history page %d = %v, want one item", index, page)
		}
		item := items[0].(map[string]any)
		assertMembers(t, item, "entry_id", "automation_id", "kind", "revision", "recorded_at", "source", "status")
		if item["entry_id"] != runID || item["automation_id"] != id || item["kind"] != "run" ||
			item["revision"] != json.Number("1") || item["source"] != "manual" || item["status"] != "succeeded" {
			t.Fatalf("history summary = %v, want Run %s", item, runID)
		}
		cursor = assertSummaryCursor(t, page, cursor, index < len(runs)-1)
	}
}

func assertSummaryCursor(t *testing.T, page map[string]any, previous string, more bool) string {
	t.Helper()
	next := pageCursor(t, page)
	_, present := page["next_cursor"]
	if present != more || (more && (next == "" || next == previous)) {
		t.Fatalf("page after %q = %v, want advancing cursor: %t", previous, page, more)
	}
	return next
}
