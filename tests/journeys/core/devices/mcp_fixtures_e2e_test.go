//go:build e2e

package devices_test

import (
	"testing"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/tests/journeys/coreharness"
)

const entityReadTool = "get_entity"

func automationFunctionsMCP(t *testing.T, client *mcp.ClientSession, arguments string) []byte {
	t.Helper()
	return coreharness.AutomationFunctionsMCP(t, client, entityReadTool, arguments)
}
