//go:build integration

package mcpapi_test

import (
	"testing"
)

func TestDateTimeDefinitionRoundTrip(t *testing.T) {
	t.Parallel()
	const original = `{"name":"Evening","enabled":false,"triggers":[],
		"conditions":{"id":"evening","kind":"date_time","annual":{"start":"12-01","end":"01-06"},"time":{"start":"15:00","end":"21:00"}},
		"steps":[{"id":"wait","kind":"delay","duration_ms":10}]}`
	const replacement = `{"name":"Overnight","enabled":false,"triggers":[],
		"conditions":{"id":"season","kind":"date_time","date":{"start":"2026-12-01","end":"2027-01-06"},"months":[12,1]},
		"steps":[{"id":"check","kind":"if","conditions":{"id":"night","kind":"date_time","time":{"start":"22:00","end":"06:00"}},
			"then":[{"id":"pick","kind":"choose","branches":[{"id":"first","conditions":{"id":"days","kind":"date_time","weekdays":["sun","mon"]},
				"steps":[{"id":"wait","kind":"delay","duration_ms":10}]}]}]}]}`
	definition := exactJSONObject(t, original)
	session := connectAutomationMCP(t, newAutomationService(t, newAPIDevices()))
	create := map[string]any{"definition": definition}
	created := exactToolBody(t, callAutomationTool(t, session, "create_automation", create))
	id := created["automation_id"].(string)
	read := func() map[string]any {
		return exactToolBody(t, callAutomationTool(t, session, "get_automation", map[string]any{"automation_id": id}))
	}
	if canonicalJSON(t, read()["definition"]) != canonicalJSON(t, definition) {
		t.Fatalf("created definition changed: %v", read())
	}
	baseline := canonicalJSON(t, read())
	for _, fields := range []string{
		``, `,"time":null`, `,"time":{"start":"10:00"}`, `,"time":{"start":"10:00","end":"11:00","zone":"UTC"}`,
		`,"time":{"start":"15:00","end":"15:00"}`, `,"time":{"start":"9:00","end":"15:00"}`,
		`,"time":{"start":"12:60","end":"15:00"}`, `,"date":{"start":"2026-01-02","end":"2026-01-01"}`,
		`,"date":{"start":"2025-02-29","end":"2025-03-01"}`, `,"annual":{"start":"04-31","end":"05-01"}`,
		`,"weekdays":["mon","mon"]`, `,"weekdays":["Mon"]`, `,"months":[]`, `,"months":[13]`,
		`,"months":[1,1]`, `,"months":["1"]`, `,"months":[1],"timezone":"UTC"`,
	} {
		definition["conditions"] = exactJSONObject(t, `{"id":"evening","kind":"date_time"`+fields+`}`)
		assertDefinitionWriteRejected(t, session, id, canonicalJSON(t, definition))
	}
	if got := canonicalJSON(t, read()); got != baseline {
		t.Fatalf("failed replacement changed revision: %s", got)
	}
	page := exactToolBody(t, callAutomationTool(t, session, "list_automations", map[string]any{}))
	if items := page["items"].([]any); len(items) != 1 {
		t.Fatalf("failed create wrote records: %v", items)
	}
	proposal := map[string]any{
		"automation_id": id, "expected_revision": 1, "definition": exactJSONObject(t, replacement), "mode": "replace",
	}
	exactToolBody(t, callAutomationTool(t, session, "present_automation", proposal))
	delete(proposal, "mode")
	exactToolBody(t, callAutomationTool(t, session, "replace_automation", proposal))
	saved := read()
	if canonicalJSON(t, saved["revision"]) != "2" ||
		canonicalJSON(t, saved["definition"]) != canonicalJSON(t, exactJSONObject(t, replacement)) {
		t.Fatalf("replacement changed: %v", saved)
	}
}
