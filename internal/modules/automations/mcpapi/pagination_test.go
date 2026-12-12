package mcpapi_test

import "testing"

func TestInvalidCursors(t *testing.T) {
	t.Parallel()
	recorder := newRecordingAutomations()
	session := connectRecordingMCP(t, recorder, nil)
	for _, test := range []struct {
		tool, detail string
		args         map[string]any
	}{
		{"list_automations", "automation cursor is invalid", map[string]any{"cursor": "not-a-cursor"}},
		{"list_automation_history", "history cursor is invalid", map[string]any{"automation_id": createdIDForInput(t), "cursor": "not-a-cursor"}},
	} {
		result := callAutomationTool(t, session, test.tool, test.args)
		want := `{"failure_code":"invalid_cursor","message":"` + test.detail + `"}`
		if got := toolErrorText(t, result); got != want {
			t.Fatalf("%s cursor failure = %s, want %s", test.tool, got, want)
		}
		if recorder.callCount != 0 {
			t.Fatalf("%s invalid cursor reached the service %d times", test.tool, recorder.callCount)
		}
	}
}
