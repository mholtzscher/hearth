package mcpapi //nolint:testpackage // Exercises the module's registered tools with recording domain doubles.

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	mcptools "github.com/mholtzscher/hearth/internal/platform/mcpapi"
)

type wireResult struct {
	IsError    bool            `json:"isError"`
	Structured json.RawMessage `json:"structuredContent"`
	Content    []struct {
		Text string `json:"text"`
	} `json:"content"`
}

type wireFailure struct {
	Code        string `json:"failure_code"`
	Message     string `json:"message"`
	Diagnostics []struct {
		Code string `json:"code"`
		Path string `json:"path"`
	} `json:"diagnostics"`
}

func failureOf(t *testing.T, result wireResult) wireFailure {
	t.Helper()
	var failure wireFailure
	if !result.IsError || len(result.Content) != 1 || string(result.Structured) != result.Content[0].Text ||
		json.Unmarshal(result.Structured, &failure) != nil {
		t.Fatalf("result = %+v, want a structured tool failure", result)
	}
	return failure
}

func callWire(t *testing.T, handler http.Handler, name, arguments string) wireResult {
	t.Helper()
	request := httptest.NewRequest(http.MethodPost, "/mcp", strings.NewReader(
		`{"jsonrpc":"2.0","id":1,"method":"tools/call","params":{"name":"`+name+`","arguments":`+arguments+`}}`,
	))
	request.Header.Set("Content-Type", "application/json")
	request.Header.Set("Accept", "application/json, text/event-stream")
	request.Header.Set("Mcp-Protocol-Version", "2025-11-25")
	response := httptest.NewRecorder()
	handler.ServeHTTP(response, request)
	if response.Code != http.StatusOK {
		t.Fatalf("HTTP %d: %s", response.Code, response.Body.String())
	}
	payload := response.Body.String()
	for line := range strings.SplitSeq(payload, "\n") {
		if data, ok := strings.CutPrefix(line, "data: "); ok {
			payload = data
			break
		}
	}
	var envelope struct {
		Result wireResult      `json:"result"`
		Error  json.RawMessage `json:"error"`
	}
	if err := json.Unmarshal([]byte(payload), &envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.Error) != 0 {
		t.Fatalf("RPC error: %s", envelope.Error)
	}
	return envelope.Result
}

func assertWireJSON(t *testing.T, result wireResult, want string) {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool error: %+v", result)
	}
	if len(result.Content) != 1 || result.Content[0].Text != string(result.Structured) {
		t.Fatalf("structured/text differ: %+v", result)
	}
	decode := func(raw []byte) any {
		t.Helper()
		var value any
		decoder := json.NewDecoder(bytes.NewReader(raw))
		decoder.UseNumber()
		if err := decoder.Decode(&value); err != nil {
			t.Fatal(err)
		}
		return value
	}
	if !reflect.DeepEqual(decode(result.Structured), decode([]byte(want))) {
		t.Fatalf("result = %s\nwant = %s", result.Structured, want)
	}
}

// The literals below define the new protocol, independently of HTTP models or
// production mappers. Complete equality also pins closed projections/omissions.
//
//nolint:paralleltest,tparallel // One recording server pins sequential calls and exactly one call per operation.
func TestRegisteredToolsReturnIndependentProjections(t *testing.T) {
	t.Parallel()
	const timestamp = "2026-10-21T12:00:00Z"
	now := time.Date(2026, 10, 21, 12, 0, 0, 0, time.UTC)
	const opaque = `{"large":9007199254740993,"tiny":1e-10000,"nullable":null}`
	view := apiEntityWithState(&devices.State{ObservationID: apiObservationID,
		Value: devices.Value(opaque), ObservedAt: now, AdapterReceivedAt: now, SourceUpdatedAt: &now})
	view.Entity.AdapterName = "private adapter name"
	view.Availability = devices.EntityAvailability{
		Status:           devices.EntityAvailabilityUnavailable,
		Source:           "adapter_health",
		Since:            now,
		EvidenceAt:       now.Add(time.Second),
		SourceObservedAt: new(now.Add(-time.Second)),
		Reason:           &devices.HealthReason{Code: "hearth.external_system_unavailable"},
	}
	view.Labels = devices.EntityLabels{
		Area: &devices.EffectiveArea{Label: apiAreaRef(), Source: devices.AreaSourceDevice},
		Tags: []devices.LabelRef{apiTagRef()},
	}
	command := listableCommand()
	command.Parameters = devices.CommandParameters(opaque)
	command.RequestedAt = now
	command.DeadlineAt = now.Add(30 * time.Second)
	command.AcceptedAt = new(now.Add(time.Second))
	command.CompletedAt = new(now.Add(2 * time.Second))
	obs := apiObservationID
	command.OutcomeObservationID = &obs
	device := devices.Device{
		ID:          apiDeviceID,
		Name:        "Effective name",
		AdapterName: "private",
		Kind:        devices.DeviceKindLight,
		Labels:      devices.DeviceLabels{Area: new(apiAreaRef()), Tags: []devices.LabelRef{apiTagRef()}},
	}
	calls := map[string]int{}
	stub := &stubDevices{}
	projectionEntityFixture(t, stub, calls, view, opaque)
	projectionReadFixture(t, stub, calls, view, device, command)
	projectionHistoryFixture(t, stub, calls, now)
	events := stub.listEntityEvents
	stub.listEntityEvents = func(
		ctx context.Context, p devices.ListEntityEventsParams,
	) (devices.Page[devices.EntityEventHistoryEntry], error) {
		page, err := events(ctx, p)
		page.Items[0].ReceivedAt = now.Add(time.Second)
		page.Items[0].RecordedAt = now.Add(2 * time.Second)
		return page, err
	}
	availability := stub.listEntityAvailabilityHistory
	stub.listEntityAvailabilityHistory = func(
		ctx context.Context, p devices.ListEntityAvailabilityParams,
	) (devices.Page[devices.HealthTransition], error) {
		page, err := availability(ctx, p)
		page.Items[0].SourceObservedAt = new(now.Add(-time.Second))
		return page, err
	}

	server := mcptools.New(mcptools.Config{Name: "test", Version: "1.0.0"})
	Register(server, stub, testPresenter())
	replace := strings.NewReplacer(
		"$E",
		string(apiEntityID),
		"$D",
		string(apiDeviceID),
		"$C",
		string(apiCommandID),
		"$O",
		string(apiObservationID),
		"$V",
		string(apiEntityEventID),
		"$A",
		string(apiAreaLabelID),
		"$G",
		string(apiTagLabelID),
		"$T",
		timestamp,
	)
	const entitySummary = `{"entity_id":"$E","device_id":"$D","name":"Power","type":"hearth.power/v1","enabled":true,"availability":{"status":"unavailable","reason_code":"hearth.external_system_unavailable"},"state":{"value":` + opaque + `,"observed_at":"$T"},"area":{"label_id":"$A","name":"Kitchen","source":"device"},"tags":[{"label_id":"$G","name":"Lamps"}],"quantities":{}}`
	const commandSummary = `{"command_id":"$C","entity_id":"$E","operation":"set","status":"satisfied","requested_at":"$T","completed_at":"2026-10-21T12:00:02Z"}`
	for _, test := range []struct{ tool, arguments, want string }{
		{"list_entities", `{}`, `{"items":[` + entitySummary + `]}`},
		{"get_entity", `{"entity_id":"$E"}`, `{"entity_id":"$E","device_id":"$D","name":"Power","type":"hearth.power/v1","enabled":true,"adapter_id":"simulator","support":{"state":{},"operations":{"set":{}}},"availability":{"status":"unavailable","reason_code":"hearth.external_system_unavailable","source":"adapter_health","since":"$T","evidence_at":"2026-10-21T12:00:01Z","source_observed_at":"2026-10-21T11:59:59Z"},"state":{"value":` + opaque + `,"observed_at":"$T","observation_id":"$O","adapter_received_at":"$T","source_updated_at":"$T"},"area":{"label_id":"$A","name":"Kitchen","source":"device"},"tags":[{"label_id":"$G","name":"Lamps"}],"quantities":{},"operations":{}}`},
		{"update_entity", `{"entity_id":"$E","enabled":false}`, `{"entity_id":"$E","name":"Power","adapter_name":"private adapter name","name_override":null,"enabled":true,"area":{"label_id":"$A","name":"Kitchen","source":"device"},"tags":[{"label_id":"$G","name":"Lamps"}]}`},
		{"execute_entity_command", `{"entity_id":"$E","operation":"set","parameters":` + opaque + `}`, `{"command_id":"$C","status":"satisfied","observation_id":"$O","value":null}`},
		{"list_entity_commands", `{"entity_id":"$E"}`, `{"items":[` + commandSummary + `]}`},
		{"list_devices", `{}`, `{"items":[{"device_id":"$D","name":"Effective name","kind":"light","area":{"label_id":"$A","name":"Kitchen"},"tags":[{"label_id":"$G","name":"Lamps"}]}]}`},
		{"get_device", `{"device_id":"$D"}`, `{"device_id":"$D","name":"Effective name","kind":"light","area":{"label_id":"$A","name":"Kitchen"},"tags":[{"label_id":"$G","name":"Lamps"}],"entities":[` + entitySummary + `]}`},
		{"get_command", `{"command_id":"$C"}`, `{"command_id":"$C","entity_id":"$E","operation":"set","status":"satisfied","requested_at":"$T","completed_at":"2026-10-21T12:00:02Z","parameters":` + opaque + `,"deadline_at":"2026-10-21T12:00:30Z","accepted_at":"2026-10-21T12:00:01Z","outcome_observation_id":"$O"}`},
		{"list_commands", `{}`, `{"items":[` + commandSummary + `]}`},
		{"list_entity_availability_history", `{"entity_id":"$E"}`, `{"items":[{"status":"unavailable","source":"adapter_health","observed_at":"$T","source_observed_at":"2026-10-21T11:59:59Z","reason_code":"hearth.external_system_unavailable"}]}`},
		{"list_entity_state_history", `{"entity_id":"$E"}`, `{"items":[{"observation_id":"$O","disposition":"applied","observed_at":"$T","adapter_received_at":"$T","value":null}]}`},
		{"list_entity_events", `{"entity_id":"$E"}`, `{"items":[{"event_id":"$V","entity_id":"$E","name":"single_press","disposition":"accepted","emitted_at":"$T","received_at":"2026-10-21T12:00:01Z","recorded_at":"2026-10-21T12:00:02Z"}]}`},
	} {
		t.Run(test.tool, func(t *testing.T) {
			assertWireJSON(
				t,
				callWire(t, server.HTTPHandler(), test.tool, replace.Replace(test.arguments)),
				replace.Replace(test.want),
			)
		})
	}
	for tool, count := range calls {
		if count != 1 {
			t.Fatalf("%s called %d times", tool, count)
		}
	}
	if len(calls) != 12 {
		t.Fatalf("calls = %#v", calls)
	}

	// Reuse the recording queries and their default-filter checks with empty first pages.
	empty := &stubDevices{
		listEntities: func(
			ctx context.Context, p devices.ListEntitiesParams,
		) (devices.Page[devices.EntityWithState], error) {
			_, err := stub.listEntities(ctx, p)
			return devices.Page[devices.EntityWithState]{}, err
		},
		listCommands: func(
			ctx context.Context, p devices.ListCommandsParams,
		) (devices.Page[devices.CommandRecord], error) {
			_, err := stub.listCommands(ctx, p)
			return devices.Page[devices.CommandRecord]{}, err
		},
	}
	emptyServer := mcptools.New(mcptools.Config{Name: "test", Version: "1.0.0"})
	Register(emptyServer, empty, testPresenter())
	for _, tool := range []string{"list_entities", "list_commands"} {
		t.Run(tool+" empty first page", func(t *testing.T) {
			clear(calls)
			assertWireJSON(t, callWire(t, emptyServer.HTTPHandler(), tool, `{}`), `{"items":[]}`)
			if len(calls) != 1 || calls[tool] != 1 {
				t.Fatalf("calls = %v, want one %s", calls, tool)
			}
		})
	}
}

func TestNullArgumentsNeverReachService(t *testing.T) {
	t.Parallel()
	server := mcptools.New(mcptools.Config{Name: "test", Version: "1.0.0"})
	Register(server, &stubDevices{}, testPresenter())
	for _, test := range []struct{ tool, arguments, code string }{
		{"get_entity", `{"entity_id":null}`, "invalid_entity_id"},
		{"get_device", `{"device_id":null}`, "invalid_device_id"},
		{"get_command", `{"command_id":null}`, "invalid_command_id"},
		{"update_device", `{"device_id":null,"name_override":"Lamp"}`, "invalid_device_id"},
		{"list_entities", `{"limit":null}`, "invalid_limit"},
		{"list_entities", `{"cursor":null}`, "invalid_arguments"},
		{"list_entities", `{"label_ids":null}`, "invalid_label_id"},
		{"list_entities", `{"types":null}`, "invalid_request"},
	} {
		t.Run(test.tool+test.arguments, func(t *testing.T) {
			t.Parallel()
			result := callWire(t, server.HTTPHandler(), test.tool, test.arguments)
			if got := failureOf(t, result).Code; got != test.code {
				t.Fatalf("failure code = %q, want %q: %s", got, test.code, result.Structured)
			}
		})
	}
}
