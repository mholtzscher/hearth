package mcpapi_test

import (
	"testing"

	automationsapi "github.com/mholtzscher/hearth/internal/modules/automations/mcpapi"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

func TestPresentAutomationExplainsQuotedDefinition(t *testing.T) {
	t.Parallel()
	server := mcptools.New(mcptools.Config{Name: "presentation-guidance", Version: "1"})
	automationsapi.Register(server, nil)
	result := callAutomationWireTool(t, server, "present_automation", `{"mode":"create","definition":"{}"}`)
	const want = `{"failure_code":"invalid_arguments","message":"definition must be a JSON object, not a JSON-encoded string"}`
	if !result.IsError || string(result.Structured) != want {
		t.Fatalf("quoted definition did not receive shape guidance: %s", result.Structured)
	}
}
