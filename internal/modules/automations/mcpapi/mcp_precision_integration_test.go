//go:build integration

package mcpapi_test

import (
	"encoding/json"
	"testing"

	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/mcpapi"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func TestAutomationMCPExactRawSaveReplaceAndPersistedRead(t *testing.T) {
	t.Parallel()
	literals := []string{"9007199254740993", "1.0000000000000001", "1e10000", "1e-10000"}
	for i, literal := range literals {
		t.Run(literal, func(t *testing.T) {
			t.Parallel()
			service := newAutomationService(t, newAPIDevices())
			server := mcptools.New(mcptools.Config{Name: "precision", Version: "1"})
			automationsapi.Register(server, service)
			definition := precisionDefinitionDocument(t, literal)
			created := callAutomationWireTool(t, server, "create_automation", `{"definition":`+definition+`}`)
			if created.IsError {
				t.Fatalf("create: %s", created.Structured)
			}
			var receipt AutomationReceiptRead
			if err := json.Unmarshal(created.Structured, &receipt); err != nil {
				t.Fatal(err)
			}
			assertPersistedLevel(t, server, receipt.ID, "1", literal)
			replacement := literals[(i+1)%len(literals)]
			definition = precisionDefinitionDocument(t, replacement)
			replaced := callAutomationWireTool(t, server, "replace_automation",
				`{"automation_id":"`+receipt.ID+`","expected_revision":1e0,"definition":`+definition+`}`)
			if replaced.IsError {
				t.Fatalf("replace: %s", replaced.Structured)
			}
			assertPersistedLevel(t, server, receipt.ID, "2", replacement)
		})
	}
}

func assertPersistedLevel(t *testing.T, server *mcptools.Server, id, revision, literal string) {
	t.Helper()
	read := callAutomationWireTool(t, server, "get_automation", `{"automation_id":"`+id+`"}`)
	if read.IsError {
		t.Fatalf("get_automation: %s", read.Structured)
	}
	body := exactJSONObject(t, string(read.Structured))
	definition := body["definition"].(map[string]any)
	step := definition["steps"].([]any)[0].(map[string]any)
	if body["revision"] != json.Number(revision) ||
		step["parameters"].(map[string]any)["level"] != json.Number(literal) {
		t.Fatalf("want revision %s with exact level %s: %s", revision, literal, read.Structured)
	}
}
