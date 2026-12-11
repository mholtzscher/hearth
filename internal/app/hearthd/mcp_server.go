package hearthd

import (
	"log/slog"

	adaptersmcp "github.com/mholtzscher/hearth/internal/modules/adapters/mcpapi"
	automationsmcp "github.com/mholtzscher/hearth/internal/modules/automations/mcpapi"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	devicesmcp "github.com/mholtzscher/hearth/internal/modules/devices/mcpapi"
	notificationsmcp "github.com/mholtzscher/hearth/internal/modules/notifications/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

const (
	// mcpName and mcpVersion mirror the identity in newHTTPHandler.
	mcpName    = "hearth"
	mcpVersion = "1.0.0"
)

// newMCPServer builds the Core MCP catalog. Application assembly builds it
// before the agent, which bridges these tools alongside its own native tools.
// A nil logger routes MCP diagnostics to [slog.Default].
func newMCPServer(
	devices devicesmcp.Devices,
	automations automationsmcp.Automations,
	notifications notificationsmcp.Notifications,
	adapters adaptersmcp.Adapters,
	functions adaptersmcp.Functions,
	logger *slog.Logger,
	presenter *devices.Presenter,
) *mcpapi.Server {
	mcpServer := mcpapi.New(mcpapi.Config{Name: mcpName, Version: mcpVersion, Logger: logger})
	// Module tools own their arguments and result projections over domain services.
	// This same catalog is used by the external endpoint and the agent bridge.
	devicesmcp.Register(mcpServer, devices, presenter)
	automationsmcp.Register(mcpServer, automations)
	notificationsmcp.Register(mcpServer, notifications)
	adaptersmcp.Register(mcpServer, adapters, functions)
	return mcpServer
}
