package httpapi //nolint:testpackage // Tests exercise package-private transport mappings and fixtures.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/pagination"
)

func TestEntityAvailabilityHistoryMapsEvidenceAndRejectsAdapterCursor(t *testing.T) {
	t.Parallel()
	observedAt := time.Date(2026, 8, 29, 15, 0, 1, 0, time.UTC)
	stub := &stubDevices{
		listEntityAvailabilityHistory: func(_ context.Context, params devices.ListEntityAvailabilityParams) (devices.Page[devices.HealthTransition], error) {
			require.Equal(t, apiEntityID, params.EntityID)
			require.Equal(t, 50, params.Limit)
			if params.BeforeReceiveOrder != nil {
				require.EqualValues(t, 8, *params.BeforeReceiveOrder)
				return devices.Page[devices.HealthTransition]{Items: []devices.HealthTransition{{
					ReceiveOrder: 7, Status: "available", Source: "entity_report",
					ObservedAt: observedAt.Add(-time.Second),
				}}}, nil
			}
			return devices.Page[devices.HealthTransition]{HasMore: true, Items: []devices.HealthTransition{{
				ReceiveOrder: 8, Status: "unavailable", Source: "adapter_health",
				Reason: &devices.HealthReason{Code: "hearth.network_unreachable"}, ObservedAt: observedAt,
			}}}, nil
		},
	}
	router, _ := testAPI(t, stub)
	const path = "/v1/entities/" + string(apiEntityID) + "/availability/history"
	response := performRequest(router, path)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var history HealthTransitionCollectionBody
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &history))
	require.Equal(t, []HealthTransitionBody{{
		Status: "unavailable", Source: "adapter_health", Reason: &HealthReasonBody{Code: "hearth.network_unreachable"},
		ObservedAt: "2026-08-29T15:00:01Z",
	}}, history.Items)
	require.NotNil(t, history.NextCursor)
	response = performRequest(router, path+"?cursor="+*history.NextCursor)
	require.Equal(t, http.StatusOK, response.Code, response.Body.String())
	var next HealthTransitionCollectionBody
	require.NoError(t, json.Unmarshal(response.Body.Bytes(), &next))
	require.Equal(t, HealthTransitionCollectionBody{Items: []HealthTransitionBody{{
		Status: "available", Source: "entity_report", ObservedAt: "2026-08-29T15:00:00Z",
	}}}, next)

	// Existing Adapter cursors retain their old scope even after transport extraction.
	cursor, err := pagination.EncodeCursor(map[string]any{
		"v": 1, "resource": "adapter_health", "parent_id": apiAdapterID, "receive_order": 12,
	})
	if err != nil {
		t.Fatal(err)
	}
	response = performRequest(router, path+"?cursor="+cursor)
	if response.Code != http.StatusBadRequest {
		t.Fatalf("cross-route cursor status = %d", response.Code)
	}
}

func TestEntityAvailabilityHistoryMapsMissingAndInvalidParents(t *testing.T) {
	t.Parallel()
	stub := &stubDevices{
		listEntityAvailabilityHistory: func(context.Context, devices.ListEntityAvailabilityParams) (devices.Page[devices.HealthTransition], error) {
			return devices.Page[devices.HealthTransition]{}, devices.ErrEntityNotFound
		},
	}
	router, api := testAPI(t, stub)
	for _, test := range []struct {
		id     string
		status int
		detail string
	}{
		{"bad", http.StatusBadRequest, "entity_id must be a canonical Hearth Entity ID"},
		{string(apiEntityID), http.StatusNotFound, "entity not found"},
	} {
		response := performRequest(router, "/v1/entities/"+test.id+"/availability/history")
		assertReadProblem(t, api, response, "/v1/entities/{entity_id}/availability/history", test.status, test.detail)
	}
}
