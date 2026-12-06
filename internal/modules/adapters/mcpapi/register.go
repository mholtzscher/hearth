package mcpapi

import mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"

// Register installs the complete Adapter catalog with independent dependencies.
func Register(server *mcptools.Server, management Adapters, functions Functions) {
	h := &handler{adapters: management, functions: functions}
	registerListAdapters(server, h)
	registerGetAdapter(server, h)
	registerRetireAdapter(server, h)
	registerListAdapterHealthHistory(server, h)
	registerListAdapterFunctions(server, h)
	registerGetAdapterFunction(server, h)
	registerInvokeAdapterFunction(server, h)
	registerListAdapterFunctionInvocations(server, h)
	registerGetAdapterFunctionInvocation(server, h)
}
