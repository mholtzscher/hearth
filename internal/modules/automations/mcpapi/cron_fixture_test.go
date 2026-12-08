package mcpapi_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"
)

func assertInvalidCronNoWrite(
	t *testing.T,
	session *mcp.ClientSession,
	definition map[string]any,
	id, baseline, want string,
) {
	t.Helper()
	for _, tool := range []string{"create_automation", "replace_automation"} {
		args := map[string]any{"definition": definition}
		if tool == "replace_automation" {
			args["automation_id"], args["expected_revision"] = id, 1
		}
		result := callAutomationTool(t, session, tool, args)
		text := toolErrorText(t, result)
		structured := canonicalJSON(t, decodeStructuredInto[map[string]any](t, result))
		if structured != want || canonicalJSON(t, exactJSONObject(t, text)) != want {
			t.Fatalf("%s error = %s (text %s), want %s", tool, structured, text, want)
		}
	}
	read := exactToolBody(t, callAutomationTool(t, session, "get_automation", map[string]any{"automation_id": id}))
	if canonicalJSON(t, read) != baseline {
		t.Fatalf("rejected replacement changed record: %v", read)
	}
	page := exactToolBody(t, callAutomationTool(t, session, "list_automations", map[string]any{}))
	items := page["items"].([]any)
	if len(items) != 1 || items[0].(map[string]any)["automation_id"] != id {
		t.Fatalf("rejected create wrote record: %v", page)
	}
	page = exactToolBody(
		t,
		callAutomationTool(t, session, "list_automation_history", map[string]any{"automation_id": id}),
	)
	if len(page["items"].([]any)) != 0 {
		t.Fatalf("invalid input wrote history: %v", page)
	}
}
