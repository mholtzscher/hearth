package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/devices/internal/apicursor"
)

func listableCommand() devices.CommandRecord {
	requestedAt := time.Date(2026, 8, 26, 12, 0, 0, 123, time.UTC)
	return devices.CommandRecord{
		ID: apiCommandID, EntityID: apiEntityID, AdapterID: "simulator",
		OperationName: "set", Parameters: devices.CommandParameters(`{"value":true}`),
		CorrelationID: "cor_01890f47-7a6b-7c4d-8e9f-0123456789ab", Status: devices.CommandStatusSatisfied,
		RequestedAt: requestedAt, DeadlineAt: requestedAt.Add(10 * time.Second),
	}
}

func commandPage() []devices.CommandRecord {
	newer, older := listableCommand(), listableCommand()
	older.ID = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ac"
	older.RequestedAt = newer.RequestedAt.Add(-time.Minute)
	older.DeadlineAt = newer.DeadlineAt.Add(-time.Minute)
	return []devices.CommandRecord{newer, older}
}

func TestListCommandsReturnsNewestFirstPageAndRegistersOpenAPI(t *testing.T) {
	t.Parallel()
	page := commandPage()
	var requested devices.ListCommandsParams
	stub := &stubDevices{listCommands: func(
		_ context.Context,
		params devices.ListCommandsParams,
	) (devices.Page[devices.CommandRecord], error) {
		requested = params
		return devices.Page[devices.CommandRecord]{Items: page}, nil
	}}
	router, openapi := testAPI(t, stub)

	response := performRequest(router, "/v1/commands?limit=50")
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	var body CommandCollectionBody
	if err := json.Unmarshal(response.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	if len(body.Items) != 2 || body.Items[0].ID != string(page[0].ID) || body.Items[1].ID != string(page[1].ID) ||
		body.Items[0].RequestedAt != "2026-08-26T12:00:00.000000123Z" ||
		body.Items[1].RequestedAt != "2026-08-26T11:59:00.000000123Z" ||
		body.Items[0].Status != "satisfied" || body.NextCursor != nil {
		t.Fatalf("body = %#v", body)
	}
	if requested.Limit != 50 || requested.EntityID != nil || requested.Status != nil ||
		requested.BeforeRequestedAt != nil || requested.BeforeID != nil {
		t.Fatalf("ListCommands params = %#v", requested)
	}
	operation := openapi.OpenAPI().Paths["/v1/commands"].Get
	if operation == nil || operation.OperationID != "list-commands" ||
		operation.Summary != "List household Command history" || len(operation.Tags) != 1 ||
		operation.Tags[0] != "Commands" {
		t.Fatalf("GET operation = %#v", operation)
	}
}

func TestListCommandsForwardsFiltersAndCursor(t *testing.T) {
	t.Parallel()
	status := devices.CommandStatusSatisfied
	entityID := apiEntityID
	first := listableCommand()
	first.ID = "cmd_01890f47-7a6b-7c4d-8e9f-0123456789ad"
	first.RequestedAt = first.RequestedAt.Add(time.Minute)
	first.DeadlineAt = first.DeadlineAt.Add(time.Minute)
	cursor, err := apicursor.EncodeCommandListCursor(first, &entityID, &status)
	if err != nil {
		t.Fatal(err)
	}
	page := commandPage()
	last := page[1]
	var requested devices.ListCommandsParams
	stub := &stubDevices{listCommands: func(
		_ context.Context,
		params devices.ListCommandsParams,
	) (devices.Page[devices.CommandRecord], error) {
		requested = params
		return devices.Page[devices.CommandRecord]{Items: page, HasMore: true}, nil
	}}
	router, _ := testAPI(t, stub)

	response := performRequest(
		router,
		"/v1/commands?limit=2&entity_id="+string(apiEntityID)+"&status=satisfied&cursor="+cursor,
	)
	if response.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
	}
	if requested.Limit != 2 || requested.EntityID == nil || *requested.EntityID != apiEntityID ||
		requested.Status == nil || *requested.Status != devices.CommandStatusSatisfied ||
		requested.BeforeRequestedAt == nil || !requested.BeforeRequestedAt.Equal(first.RequestedAt) ||
		requested.BeforeID == nil || *requested.BeforeID != first.ID {
		t.Fatalf("ListCommands params = %#v", requested)
	}
	var body CommandCollectionBody
	if unmarshalErr := json.Unmarshal(response.Body.Bytes(), &body); unmarshalErr != nil {
		t.Fatal(unmarshalErr)
	}
	if body.NextCursor == nil {
		t.Fatal("HasMore page omitted next_cursor")
	}
	at, id, cursorErr := apicursor.DecodeCommandListCursor(*body.NextCursor, requested.EntityID, requested.Status)
	if cursorErr != nil {
		t.Fatalf("next cursor does not decode under request filters: %v", cursorErr)
	}
	if at == nil || !at.Equal(last.RequestedAt) || id == nil || *id != last.ID {
		t.Fatalf("next cursor = (%v, %v), want (%v, %s)", at, id, last.RequestedAt, last.ID)
	}
}

func TestListCommandsMapsStandardErrors(t *testing.T) {
	t.Parallel()
	first := listableCommand()
	unfilteredCursor, err := apicursor.EncodeCommandListCursor(first, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	entityCursor, err := apicursor.EncodeCommandCursor(first)
	if err != nil {
		t.Fatal(err)
	}
	tests := []struct {
		name    string
		path    string
		devices *stubDevices
		status  int
		detail  string
	}{
		{
			"invalid entity filter",
			"/v1/commands?entity_id=not-an-id",
			&stubDevices{},
			http.StatusBadRequest,
			"entity_id must be a canonical Hearth Entity ID",
		},
		{
			"invalid status filter",
			"/v1/commands?status=exploded",
			&stubDevices{},
			http.StatusBadRequest,
			"invalid status",
		},
		{
			"per-entity cursor rejected",
			"/v1/commands?cursor=" + entityCursor,
			&stubDevices{},
			http.StatusBadRequest,
			"invalid cursor",
		},
		{
			"cursor filter mismatch",
			"/v1/commands?entity_id=" + string(apiEntityID) + "&cursor=" + unfilteredCursor,
			&stubDevices{},
			http.StatusBadRequest,
			"invalid cursor",
		},
		{
			"invalid page",
			"/v1/commands",
			&stubDevices{listCommands: func(
				context.Context,
				devices.ListCommandsParams,
			) (devices.Page[devices.CommandRecord], error) {
				return devices.Page[devices.CommandRecord]{}, devices.ErrInvalidPage
			}},
			http.StatusBadRequest,
			"invalid page",
		},
		{
			"internal",
			"/v1/commands",
			&stubDevices{listCommands: func(
				context.Context,
				devices.ListCommandsParams,
			) (devices.Page[devices.CommandRecord], error) {
				return devices.Page[devices.CommandRecord]{}, errors.New("SQLite unavailable")
			}},
			http.StatusInternalServerError,
			"internal error",
		},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			t.Parallel()
			router, _ := testAPI(t, test.devices)
			response := performRequest(router, test.path)
			if response.Code != test.status {
				t.Fatalf("status = %d, body = %s", response.Code, response.Body.String())
			}
			var errorBody struct {
				Status int    `json:"status"`
				Detail string `json:"detail"`
			}
			if unmarshalErr := json.Unmarshal(response.Body.Bytes(), &errorBody); unmarshalErr != nil {
				t.Fatal(unmarshalErr)
			}
			if errorBody.Status != test.status || errorBody.Detail != test.detail {
				t.Fatalf("error body = %#v", errorBody)
			}
		})
	}
}
