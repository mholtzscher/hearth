package mcpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"bytes"
	"context"
	"errors"
	"log/slog"
	"testing"
	"time"

	"github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/mholtzscher/hearth/internal/modules/adapters"
	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/internal/apicursor"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
	"github.com/mholtzscher/hearth/internal/platform/mcpapi/mcptest"
)

func mcpSession(t *testing.T, service Devices) *mcp.ClientSession {
	t.Helper()
	return mcpSessionWithServer(t, mcptools.New(mcptools.Config{Name: "hearth", Version: "1.0.0"}), service)
}

func mcpSessionWithLogs(t *testing.T, service Devices, logs *bytes.Buffer) *mcp.ClientSession {
	t.Helper()
	server := mcptools.New(mcptools.Config{
		Name: "hearth", Version: "1.0.0", Logger: slog.New(slog.NewJSONHandler(logs, nil)),
	})
	return mcpSessionWithServer(t, server, service)
}

func mcpSessionWithServer(t *testing.T, server *mcptools.Server, service Devices) *mcp.ClientSession {
	t.Helper()
	Register(server, service, testPresenter())
	return mcptest.Connect(t, server)
}

// TestDevicesToolCatalog preserves Devices and Adapters tool names,
// descriptions, and typed schemas across the module cutover.
func TestDevicesToolCatalog(t *testing.T) {
	t.Parallel()
	session := mcpSession(t, &stubDevices{})
	listed, err := session.ListTools(t.Context(), nil)
	if err != nil {
		t.Fatalf("list tools: %v", err)
	}
	want := []string{
		"list_entities",
		"get_entity",
		"update_entity",
		"execute_entity_command",
		"list_entity_commands",
		"list_devices",
		"get_device",
		"update_device",
		"list_labels",
		"create_label",
		"rename_label",
		"delete_label",
		"get_command",
		"list_commands",
		"list_entity_availability_history",
		"list_entity_state_history",
		"query_entity_state_history",
		"list_entity_events",
	}
	if len(listed.Tools) != len(want) {
		t.Fatalf("tools = %d, want %d", len(listed.Tools), len(want))
	}
	registered := make(map[string]*mcp.Tool, len(listed.Tools))
	for _, tool := range listed.Tools {
		registered[tool.Name] = tool
	}
	for _, name := range want {
		tool, present := registered[name]
		if !present {
			t.Fatalf("tool %q is missing", name)
		}
		if tool.Description == "" || tool.InputSchema == nil || tool.OutputSchema != nil {
			t.Fatalf("tool %q = %#v", name, tool)
		}
	}
}

// TestMCPEntityToolsTranslateToServiceCalls proves the Entity tools translate
// flat MCP arguments into domain calls and independent projections.
func TestMCPEntityToolsTranslateToServiceCalls(t *testing.T) {
	t.Parallel()
	var listParams devices.ListEntitiesParams
	var requestedEntityID devices.EntityID
	var patchedIDs []devices.EntityID
	var commandInput devices.CommandInput
	stub := &stubDevices{
		listEntities: func(
			_ context.Context,
			params devices.ListEntitiesParams,
		) (devices.Page[devices.EntityWithState], error) {
			listParams = params
			return devices.Page[devices.EntityWithState]{
				Items: []devices.EntityWithState{apiEntityWithState(nil)},
			}, nil
		},
		getEntity: func(_ context.Context, entityID devices.EntityID) (devices.EntityWithState, error) {
			requestedEntityID = entityID
			return apiEntityWithState(nil), nil
		},
		patchEntity: func(
			_ context.Context,
			entityID devices.EntityID,
			patch devices.EntityPatch,
		) (devices.EntityWithState, error) {
			if patch.Enabled == nil || *patch.Enabled || patch.NameEdit != nil {
				t.Errorf("update_entity patch = %+v", patch)
				return devices.EntityWithState{}, errors.New("unexpected patch")
			}
			patchedIDs = append(patchedIDs, entityID)
			view := apiEntityWithState(nil)
			view.Entity.ID = entityID
			view.Entity.Enabled = *patch.Enabled
			return view, nil
		},
		executeCommand: func(_ context.Context, input devices.CommandInput) (devices.CommandResult, error) {
			commandInput = input
			observationID := apiObservationID
			value := devices.Value(`true`)
			return devices.CommandResult{
				CommandID: apiCommandID, Outcome: devices.OutcomeObserved,
				ObservationID: &observationID, Value: &value,
			}, nil
		},
	}
	session := mcpSession(t, stub)

	listed := mcpCallTool(t, session, "list_entities", map[string]any{
		"device_id": string(apiDeviceID), "limit": 5,
	})
	var collection Page[EntitySummary]
	mcpBody(t, listed, &collection)
	if len(collection.Items) != 1 || collection.Items[0].EntityID != string(apiEntityID) ||
		collection.Items[0].State != nil {
		t.Fatalf("list_entities body = %#v", collection)
	}
	if listParams.Limit != 5 || listParams.DeviceID == nil || *listParams.DeviceID != apiDeviceID {
		t.Fatalf("ListEntities params = %#v", listParams)
	}

	single := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": string(apiEntityID)})
	var entity EntityDetail
	mcpBody(t, single, &entity)
	if entity.EntityID != string(apiEntityID) || entity.Name != "Power" || !entity.Enabled {
		t.Fatalf("get_entity body = %#v", entity)
	}
	if requestedEntityID != apiEntityID {
		t.Fatalf("GetEntity ID = %q", requestedEntityID)
	}

	const patchID = devices.EntityID("ent_01890f47-7a6b-7c4d-8e9f-0123456789ac")
	patched := mcpCallTool(t, session, "update_entity", map[string]any{
		"entity_id": string(patchID), "enabled": false,
	})
	var updated map[string]any
	mcpBody(t, patched, &updated)
	if len(patchedIDs) != 1 || patchedIDs[0] != patchID {
		t.Fatalf("PatchEntity IDs = %v, want [%s]", patchedIDs, patchID)
	}
	if updated["entity_id"] != string(patchID) || updated["enabled"] != false {
		t.Fatalf("update_entity body = %#v", updated)
	}

	executed := mcpCallTool(t, session, "execute_entity_command", map[string]any{
		"entity_id": string(apiEntityID), "operation": "set", "parameters": map[string]any{"value": true},
	})
	var result CommandReceipt
	mcpBody(t, executed, &result)
	if result.CommandID != string(apiCommandID) || result.Status != "satisfied" ||
		result.ObservationID == nil || *result.ObservationID != string(apiObservationID) ||
		string(result.Value) != "true" {
		t.Fatalf("execute_entity_command body = %#v", result)
	}
	if commandInput.EntityID != apiEntityID || commandInput.OperationName != devices.OperationName("set") ||
		string(commandInput.Parameters) != `{"value":true}` {
		t.Fatalf("ExecuteCommand input = %#v", commandInput)
	}
	if commandInput.ID != "" || commandInput.CorrelationID != "" {
		t.Fatalf("MCP supplied internal command identities: %#v", commandInput)
	}
}

// TestMCPEntityHistoryToolsTranslateToServiceCalls proves the Entity history
// tools forward their filters, limits, and pages to their domain reads.
func TestMCPEntityHistoryToolsTranslateToServiceCalls(t *testing.T) {
	t.Parallel()
	var commandsParams devices.ListEntityCommandsParams
	var stateParams []devices.ListEntityStateHistoryParams
	var eventsParams devices.ListEntityEventsParams
	var availabilityParams devices.ListEntityAvailabilityParams
	stub := &stubDevices{
		listEntityCommands: func(
			_ context.Context,
			params devices.ListEntityCommandsParams,
		) (devices.Page[devices.CommandRecord], error) {
			commandsParams = params
			return devices.Page[devices.CommandRecord]{Items: []devices.CommandRecord{listableCommand()}}, nil
		},
		listEntityStateHistory: func(
			_ context.Context,
			params devices.ListEntityStateHistoryParams,
		) (devices.Page[devices.EntityStateHistoryEntry], error) {
			stateParams = append(stateParams, params)
			return devices.Page[devices.EntityStateHistoryEntry]{
				Items: []devices.EntityStateHistoryEntry{apiStateHistoryEntry(3)},
			}, nil
		},
		listEntityEvents: func(
			_ context.Context,
			params devices.ListEntityEventsParams,
		) (devices.Page[devices.EntityEventHistoryEntry], error) {
			eventsParams = params
			return devices.Page[devices.EntityEventHistoryEntry]{
				Items: []devices.EntityEventHistoryEntry{apiEntityEventEntry(3)},
			}, nil
		},
		listEntityAvailabilityHistory: func(
			_ context.Context,
			params devices.ListEntityAvailabilityParams,
		) (devices.Page[devices.HealthTransition], error) {
			availabilityParams = params
			return devices.Page[devices.HealthTransition]{Items: []devices.HealthTransition{{
				Status: "available", Source: "entity_report",
				ObservedAt: time.Date(2026, 8, 29, 15, 0, 0, 0, time.UTC), ReceiveOrder: 3,
			}}}, nil
		},
	}
	session := mcpSession(t, stub)

	entityArguments := map[string]any{"entity_id": string(apiEntityID)}
	commandPage := mcpCallTool(t, session, "list_entity_commands", entityArguments)
	var commands Page[CommandSummary]
	mcpBody(t, commandPage, &commands)
	if commandsParams.EntityID != apiEntityID || commandsParams.Limit != 50 ||
		commandsParams.BeforeID != nil || len(commands.Items) != 1 {
		t.Fatalf("ListEntityCommands params = %#v, body = %#v", commandsParams, commands)
	}

	statePage := mcpCallTool(t, session, "list_entity_state_history", entityArguments)
	var history Page[StateHistoryEntry]
	mcpBody(t, statePage, &history)
	filteredPage := mcpCallTool(t, session, "list_entity_state_history", map[string]any{
		"entity_id": string(apiEntityID), "disposition": "all",
	})
	var filtered Page[StateHistoryEntry]
	mcpBody(t, filteredPage, &filtered)
	if len(stateParams) != 2 || stateParams[0].Filter != devices.EntityStateHistoryFilterUpdates ||
		stateParams[1].Filter != devices.EntityStateHistoryFilterAll {
		t.Fatalf("ListEntityStateHistory params = %#v", stateParams)
	}
	if len(history.Items) != 1 || history.Items[0].Disposition != "applied" {
		t.Fatalf("State history body = %#v", history)
	}

	eventPage := mcpCallTool(t, session, "list_entity_events", entityArguments)
	var events Page[EntityEvent]
	mcpBody(t, eventPage, &events)
	if eventsParams.EntityID != apiEntityID || eventsParams.BeforeReceiveOrder != nil ||
		len(events.Items) != 1 || events.Items[0].Name != "single_press" {
		t.Fatalf("ListEntityEvents params = %#v, body = %#v", eventsParams, events)
	}

	availabilityPage := mcpCallTool(t, session, "list_entity_availability_history", entityArguments)
	var availability Page[HealthTransition]
	mcpBody(t, availabilityPage, &availability)
	if availabilityParams.EntityID != apiEntityID || availabilityParams.Limit != 50 ||
		len(availability.Items) != 1 || availability.Items[0].Status != "available" {
		t.Fatalf("ListEntityAvailabilityHistory params = %#v, body = %#v", availabilityParams, availability)
	}
}

// TestMCPDeviceAndCommandToolsTranslateToServiceCalls proves the Device and
// household Command tools translate their filters and embedded page arguments.
func TestMCPDeviceAndCommandToolsTranslateToServiceCalls(t *testing.T) {
	t.Parallel()
	var deviceParams devices.ListDevicesParams
	var getDeviceParams devices.GetDeviceParams
	var commandID devices.CommandID
	var commandsParams devices.ListCommandsParams
	stub := &stubDevices{
		listDevices: func(
			_ context.Context,
			params devices.ListDevicesParams,
		) (devices.Page[devices.Device], error) {
			deviceParams = params
			return devices.Page[devices.Device]{Items: []devices.Device{{
				ID: apiDeviceID, Kind: devices.DeviceKindLight, Name: "Office",
			}}}, nil
		},
		getDevice: func(_ context.Context, params devices.GetDeviceParams) (devices.DeviceAggregate, error) {
			getDeviceParams = params
			return devices.DeviceAggregate{
				Device: devices.Device{ID: apiDeviceID, Kind: devices.DeviceKindLight, Name: "Office"},
				Entities: devices.Page[devices.EntityWithState]{
					Items: []devices.EntityWithState{apiEntityWithState(nil)},
				},
			}, nil
		},
		getCommand: func(_ context.Context, id devices.CommandID) (devices.CommandRecord, error) {
			commandID = id
			return listableCommand(), nil
		},
		listCommands: func(
			_ context.Context,
			params devices.ListCommandsParams,
		) (devices.Page[devices.CommandRecord], error) {
			commandsParams = params
			return devices.Page[devices.CommandRecord]{Items: []devices.CommandRecord{listableCommand()}}, nil
		},
	}
	session := mcpSession(t, stub)

	devicesPage := mcpCallTool(t, session, "list_devices", map[string]any{"limit": 10})
	var collection Page[DeviceSummary]
	mcpBody(t, devicesPage, &collection)
	if deviceParams.Limit != 10 || deviceParams.AfterID != nil || len(collection.Items) != 1 ||
		collection.Items[0].Name != "Office" {
		t.Fatalf("ListDevices params = %#v, body = %#v", deviceParams, collection)
	}

	deviceDetail := mcpCallTool(t, session, "get_device", map[string]any{
		"device_id": string(apiDeviceID), "entity_limit": 3,
	})
	var detail DeviceDetail
	mcpBody(t, deviceDetail, &detail)
	if getDeviceParams.ID != apiDeviceID || getDeviceParams.EntityLimit != 3 ||
		getDeviceParams.AfterEntityID != nil || detail.DeviceID != string(apiDeviceID) ||
		len(detail.Entities) != 1 {
		t.Fatalf("GetDevice params = %#v, body = %#v", getDeviceParams, detail)
	}

	entityCursor, err := apicursor.EncodeDeviceEntitiesCursor(apiEntityID, apiDeviceID)
	if err != nil {
		t.Fatalf("encode embedded Entity cursor: %v", err)
	}
	mcpCallTool(t, session, "get_device", map[string]any{
		"device_id": string(apiDeviceID), "entity_cursor": entityCursor,
	})
	if getDeviceParams.AfterEntityID == nil || *getDeviceParams.AfterEntityID != apiEntityID {
		t.Fatalf("GetDevice embedded Entity cursor = %#v", getDeviceParams)
	}

	commandRecord := mcpCallTool(t, session, "get_command", map[string]any{
		"command_id": string(apiCommandID),
	})
	var record CommandDetail
	mcpBody(t, commandRecord, &record)
	if commandID != apiCommandID || record.CommandID != string(apiCommandID) || record.Status != "satisfied" {
		t.Fatalf("GetCommand ID = %q, body = %#v", commandID, record)
	}

	commandHistory := mcpCallTool(t, session, "list_commands", map[string]any{
		"entity_id": string(apiEntityID), "status": "satisfied", "limit": 7,
	})
	var history Page[CommandSummary]
	mcpBody(t, commandHistory, &history)
	if commandsParams.Limit != 7 || commandsParams.EntityID == nil || *commandsParams.EntityID != apiEntityID ||
		commandsParams.Status == nil || *commandsParams.Status != devices.CommandStatusSatisfied ||
		len(history.Items) != 1 {
		t.Fatalf("ListCommands params = %#v, body = %#v", commandsParams, history)
	}

	unfiltered := mcpCallTool(t, session, "list_commands", map[string]any{})
	var unfilteredHistory Page[CommandSummary]
	mcpBody(t, unfiltered, &unfilteredHistory)
	if commandsParams.EntityID != nil || commandsParams.Status != nil ||
		commandsParams.Limit != 50 {
		t.Fatalf("unfiltered ListCommands params = %#v", commandsParams)
	}
}

// TestMCPForwardsOpaqueCursorsAndAppliesTheSharedPageDefault proves tools return
// an opaque next_cursor, decode its scoped position on the next call, and apply the
// 50-row default when a client omits the limit.
func TestMCPForwardsOpaqueCursorsAndAppliesTheSharedPageDefault(t *testing.T) {
	t.Parallel()
	var requested []devices.ListEntitiesParams
	stub := &stubDevices{listEntities: func(
		_ context.Context,
		params devices.ListEntitiesParams,
	) (devices.Page[devices.EntityWithState], error) {
		requested = append(requested, params)
		if len(requested) == 1 {
			if params.AfterID != nil {
				t.Fatalf("first page AfterID = %v", params.AfterID)
			}
			return devices.Page[devices.EntityWithState]{
				Items:   []devices.EntityWithState{apiEntityWithState(nil)},
				HasMore: true,
			}, nil
		}
		return devices.Page[devices.EntityWithState]{}, nil
	}}
	session := mcpSession(t, stub)

	first := mcpCallTool(t, session, "list_entities", map[string]any{})
	var page Page[EntitySummary]
	mcpBody(t, first, &page)
	if page.NextCursor == nil || *page.NextCursor == "" {
		t.Fatalf("first page body = %#v, want a next_cursor", page)
	}
	if requested[0].Limit != 50 {
		t.Fatalf("default limit = %d, want 50", requested[0].Limit)
	}

	second := mcpCallTool(t, session, "list_entities", map[string]any{"cursor": *page.NextCursor})
	var continued Page[EntitySummary]
	mcpBody(t, second, &continued)
	if len(requested) != 2 {
		t.Fatalf("service calls = %d, want 2", len(requested))
	}
	if requested[1].AfterID == nil || *requested[1].AfterID != apiEntityID {
		t.Fatalf("second page params = %#v", requested[1])
	}
	if continued.NextCursor != nil {
		t.Fatalf("final page body = %#v, want no next_cursor", continued)
	}
}

// TestMCPRejectsMalformedArgumentsBeforeTheService proves decoding and schema
// validation reject malformed tool input without reaching the service. A
// malformed scalar the decode path rejects carries its stable failure code in
// both structured content and the JSON text.
func TestMCPRejectsMalformedArgumentsBeforeTheService(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name      string
		tool      string
		arguments map[string]any
		code      string
	}{
		{"malformed entity ID", "get_entity", map[string]any{"entity_id": "not-an-id"}, "invalid_entity_id"},
		{
			"malformed entity ID in a command",
			"execute_entity_command",
			map[string]any{"entity_id": "not-an-id", "operation": "set", "parameters": map[string]any{"value": true}},
			"invalid_entity_id",
		},
		{"malformed device ID", "get_device", map[string]any{"device_id": "not-a-device"}, "invalid_device_id"},
		{
			"malformed optional device ID",
			"list_entities",
			map[string]any{"device_id": "not-a-device"},
			"invalid_device_id",
		},
		{
			"malformed optional entity ID",
			"list_commands",
			map[string]any{"entity_id": "not-an-id"},
			"invalid_entity_id",
		},
		{
			"malformed command ID",
			"get_command",
			map[string]any{"command_id": string(apiEntityID)},
			"invalid_command_id",
		},
		{"limit above the range", "list_entities", map[string]any{"limit": 201}, "invalid_limit"},
		{"limit below the range", "list_entities", map[string]any{"limit": 0}, "invalid_limit"},
		{
			"entity limit above the range",
			"get_device",
			map[string]any{"device_id": string(apiDeviceID), "entity_limit": 201},
			"invalid_limit",
		},
		// Shared schema validation classifies these without a field-specific code.
		{"missing required argument", "get_entity", map[string]any{}, "invalid_arguments"},
		{
			"unknown argument", "get_entity", map[string]any{"entity_id": string(apiEntityID), "verbose": true},
			"invalid_arguments",
		},
		{
			"reserved command identity",
			"execute_entity_command",
			map[string]any{
				"entity_id": string(apiEntityID), "operation": "set",
				"parameters": map[string]any{"value": true}, "command_id": string(apiCommandID),
			},
			"invalid_arguments",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			// stubDevices panics on any call: invalid input must never reach it.
			session := mcpSession(t, &stubDevices{})
			result := mcpCallTool(t, session, test.tool, test.arguments)
			fields := mcpFailureFields(t, result)
			message, _ := fields["message"].(string)
			if fields["failure_code"] != test.code || message == "" {
				t.Fatalf("%s failure = %#v, want code %q and a message", test.tool, fields, test.code)
			}
		})
	}
}

// TestMCPMapsReadFailuresToStableFailureCodes proves each read's domain failure
// reaches the agent as an isError result carrying its stable failure code.
func TestMCPMapsReadFailuresToStableFailureCodes(t *testing.T) {
	t.Parallel()
	unavailable := errors.New("SQLite unavailable")
	tests := []struct {
		name      string
		service   *stubDevices
		tool      string
		arguments map[string]any
		code      string
	}{
		{
			"entity not found",
			&stubDevices{getEntity: func(context.Context, devices.EntityID) (devices.EntityWithState, error) {
				return devices.EntityWithState{}, devices.ErrEntityNotFound
			}},
			"get_entity", map[string]any{"entity_id": string(apiEntityID)}, "entity_not_found",
		},
		{
			"device not found",
			&stubDevices{getDevice: func(context.Context, devices.GetDeviceParams) (devices.DeviceAggregate, error) {
				return devices.DeviceAggregate{}, devices.ErrDeviceNotFound
			}},
			"get_device", map[string]any{"device_id": string(apiDeviceID)}, "device_not_found",
		},
		{
			"command not found",
			&stubDevices{getCommand: func(context.Context, devices.CommandID) (devices.CommandRecord, error) {
				return devices.CommandRecord{}, devices.ErrCommandNotFound
			}},
			"get_command", map[string]any{"command_id": string(apiCommandID)}, "command_not_found",
		},
		{
			"entity history parent not found",
			&stubDevices{listEntityEvents: func(
				context.Context,
				devices.ListEntityEventsParams,
			) (devices.Page[devices.EntityEventHistoryEntry], error) {
				return devices.Page[devices.EntityEventHistoryEntry]{}, devices.ErrEntityNotFound
			}},
			"list_entity_events", map[string]any{"entity_id": string(apiEntityID)}, "entity_not_found",
		},
		{
			"rejected page",
			&stubDevices{listEntities: func(
				context.Context,
				devices.ListEntitiesParams,
			) (devices.Page[devices.EntityWithState], error) {
				return devices.Page[devices.EntityWithState]{}, devices.ErrInvalidPage
			}},
			"list_entities", map[string]any{}, "invalid_request",
		},
		{
			"uninterpretable cursor",
			&stubDevices{},
			"list_entities", map[string]any{"cursor": "not-a-cursor"}, "invalid_request",
		},
		{
			"command collection unavailable",
			&stubDevices{listCommands: func(
				context.Context, devices.ListCommandsParams,
			) (devices.Page[devices.CommandRecord], error) {
				return devices.Page[devices.CommandRecord]{}, unavailable
			}},
			"list_commands", map[string]any{}, "internal_error",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			session := mcpSession(t, test.service)
			result := mcpCallTool(t, session, test.tool, test.arguments)
			fields := mcpFailureFields(t, result)
			if fields["failure_code"] != test.code {
				t.Fatalf("%s error = %#v, want the %q failure code", test.tool, fields, test.code)
			}
		})
	}
}

// TestMCPMapsEveryCommandFailureToItsDurableCode proves each ExecuteCommand
// outcome crosses as the durable Command failure code.
func TestMCPMapsEveryCommandFailureToItsDurableCode(t *testing.T) {
	t.Parallel()
	execution := func(err error) error {
		return &devices.CommandExecutionError{CommandID: apiCommandID, Err: err}
	}
	tests := []struct {
		name   string
		cause  error
		code   string
		status string
	}{
		{"disabled Entity", execution(devices.ErrEntityDisabled), "entity_disabled", "entity_disabled"},
		{"unhealthy Adapter", execution(adapters.ErrAdapterUnhealthy), "adapter_unhealthy", "adapter_unhealthy"},
		{"unavailable Entity", execution(devices.ErrEntityUnavailable), "entity_unavailable", "entity_unavailable"},
		{"upstream rejection", execution(devices.ErrUpstreamRejected), "upstream_rejected", "rejected"},
		{"outcome timeout", execution(devices.ErrOutcomeTimeout), "outcome_timeout", "outcome_timeout"},
		{"closed Command admission", devices.ErrCommandUnavailable, "command_unavailable", ""},
		{"invalid Command", devices.ErrInvalidCommand, "invalid_request", ""},
		{"unknown Entity", devices.ErrEntityNotFound, "entity_not_found", ""},
		{"internal failure", execution(errors.New("SQLite unavailable")), "internal_error", ""},
	}
	arguments := map[string]any{
		"entity_id": string(apiEntityID), "operation": "set", "parameters": map[string]any{"value": true},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			session := mcpSession(t, &stubDevices{executeCommand: func(
				context.Context,
				devices.CommandInput,
			) (devices.CommandResult, error) {
				return devices.CommandResult{}, test.cause
			}})
			result := mcpCallTool(t, session, "execute_entity_command", arguments)
			fields := mcpFailureFields(t, result)
			if fields["failure_code"] != test.code {
				t.Fatalf("failure %v error = %#v, want the %q code", test.cause, fields, test.code)
			}
			if test.status == "" {
				_, hasID := fields["command_id"]
				_, hasStatus := fields["status"]
				if hasID || hasStatus {
					t.Fatalf("unexpected Command details: %#v", fields)
				}
			} else if fields["status"] != test.status || fields["command_id"] != string(apiCommandID) {
				t.Fatalf("failure = %#v, want status %q and command %s", fields, test.status, apiCommandID)
			}
			if test.code == "entity_disabled" && fields["message"] != "entity is disabled" {
				t.Fatalf("disabled Entity message = %#v", fields["message"])
			}
		})
	}
}

// TestMCPExecuteEntityCommandLogsInternalCauseWithoutLeakingIt proves a
// production internal failure emits one structured server diagnostic with safe
// metadata while the raw cause never reaches the client or the log.
func TestMCPExecuteEntityCommandLogsInternalCauseWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	const cause = "SQLite unavailable: /var/lib/hearth/hearth.db"
	var logs bytes.Buffer
	session := mcpSessionWithLogs(t, &stubDevices{executeCommand: func(
		context.Context,
		devices.CommandInput,
	) (devices.CommandResult, error) {
		return devices.CommandResult{}, errors.New(cause)
	}}, &logs)

	result := mcpCallTool(t, session, "execute_entity_command", map[string]any{
		"entity_id": string(apiEntityID), "operation": "set", "parameters": map[string]any{"value": true},
	})
	mcpAssertInternalFailureLogged(t, result, &logs, "execute_entity_command", "hearth.db")
}

// TestMCPReadLogsInternalServiceCauseWithoutLeakingIt proves a production
// internal failure on a read emits one structured server diagnostic
// with safe metadata while the raw service cause stays out of both halves. The
// domain cause remains diagnosable without exposing its private message.
func TestMCPReadLogsInternalServiceCauseWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	const cause = "SQLite unavailable: /var/lib/hearth/hearth.db"
	var logs bytes.Buffer
	session := mcpSessionWithLogs(t, &stubDevices{getEntity: func(
		context.Context,
		devices.EntityID,
	) (devices.EntityWithState, error) {
		return devices.EntityWithState{}, errors.New(cause)
	}}, &logs)

	result := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": string(apiEntityID)})
	mcpAssertInternalFailureLogged(t, result, &logs, "get_entity", "hearth.db")
}

// TestMCPReadLogsInternalMappingCauseWithoutLeakingIt proves a response-mapping
// failure reaches the diagnostic log as safe metadata with its raw cause absent.
func TestMCPReadLogsInternalMappingCauseWithoutLeakingIt(t *testing.T) {
	t.Parallel()
	const sentinel = "PRIVATE-malformed-support"
	var logs bytes.Buffer
	session := mcpSessionWithLogs(t, &stubDevices{getEntity: func(
		context.Context,
		devices.EntityID,
	) (devices.EntityWithState, error) {
		entity := apiEntityWithState(nil)
		entity.Entity.Support = devices.EntitySupport("{" + sentinel)
		return entity, nil
	}}, &logs)

	result := mcpCallTool(t, session, "get_entity", map[string]any{"entity_id": string(apiEntityID)})
	mcpAssertInternalFailureLogged(t, result, &logs, "get_entity", "marshal tool output", "invalid character", sentinel)
}

// TestMCPExecuteEntityCommandBlocksUntilTheTerminalOutcome proves the tool
// delegates the blocking ExecuteCommand unchanged: it returns only after the
// service reports the Command's terminal outcome.
func TestMCPExecuteEntityCommandBlocksUntilTheTerminalOutcome(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	started := make(chan struct{})
	terminal := make(chan devices.CommandResult)
	stub := &stubDevices{executeCommand: func(
		_ context.Context,
		_ devices.CommandInput,
	) (devices.CommandResult, error) {
		close(started)
		select {
		case outcome := <-terminal:
			return outcome, nil
		case <-ctx.Done():
			return devices.CommandResult{}, ctx.Err()
		}
	}}
	session := mcpSession(t, stub)
	type response struct {
		result *mcp.CallToolResult
		err    error
	}
	done := make(chan response, 1)
	go func() {
		result, err := session.CallTool(ctx, &mcp.CallToolParams{
			Name: "execute_entity_command",
			Arguments: map[string]any{
				"entity_id": string(apiEntityID), "operation": "set",
				"parameters": map[string]any{"value": true},
			},
		})
		done <- response{result, err}
	}()

	select {
	case <-started:
	case reply := <-done:
		t.Fatalf("execute_entity_command returned before service entry: %+v, %v", reply.result, reply.err)
	case <-ctx.Done():
		t.Fatal("timed out waiting for ExecuteCommand to start")
	}
	// Only the terminal handoff supplies these IDs, even if an early reply is still in transit.
	commandID, err := devices.NewCommandID()
	if err != nil {
		t.Fatal(err)
	}
	observationID, err := devices.NewObservationID()
	if err != nil {
		t.Fatal(err)
	}
	value := devices.Value(`true`)
	select {
	case terminal <- devices.CommandResult{
		CommandID: commandID, Outcome: devices.OutcomeObserved,
		ObservationID: &observationID, Value: &value,
	}:
	case reply := <-done:
		t.Fatalf("execute_entity_command returned before the terminal outcome: %+v, %v", reply.result, reply.err)
	case <-ctx.Done():
		t.Fatal("timed out releasing ExecuteCommand")
	}
	var result *mcp.CallToolResult
	select {
	case reply := <-done:
		if reply.err != nil {
			t.Fatalf("call execute_entity_command: %v", reply.err)
		}
		result = reply.result
	case <-ctx.Done():
		t.Fatal("timed out waiting for execute_entity_command after release")
	}
	if result == nil {
		t.Fatal("execute_entity_command returned no result")
	}
	var body CommandReceipt
	mcpBody(t, result, &body)
	if body.CommandID != string(commandID) || body.Status != "satisfied" ||
		body.ObservationID == nil || *body.ObservationID != string(observationID) {
		t.Fatalf("receipt = %#v, want command %s and observation %s", body, commandID, observationID)
	}
}
