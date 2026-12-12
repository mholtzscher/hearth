//go:build integration

package hearthd //nolint:testpackage // Exercises production Core and SDK boundaries.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/sdk/adapter"
)

const outlookJourneySupport = `{"state":{"series":[
	{"key":"ragweed_pollen","name":"Ragweed","unit":"1","quantity_kind":"category_level","minimum":1,"maximum":5,
	 "scale":{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"Moderate","concern":"elevated"},{"from":3,"words":"High","concern":"elevated"},{"from":4,"words":"Very high","concern":"high"},{"from":5,"words":"Extreme","concern":"high"}]},
	 "detail":{"name":"Count","unit":"/m³","quantity_kind":"allergen_concentration","minimum":0,"maximum":1000000}},
	{"key":"heat","name":"Heat","unit":"Cel","quantity_kind":"temperature","minimum":-50,"maximum":60,
	 "scale":{"kind":"continuous","bands":[{"from":-50,"words":"Comfortable","concern":"normal"},{"from":30,"words":"Hot","concern":"high"}]}}
]},"operations":{}}`

// TestOutlookPresentationThroughCore reads a daily outlook through HTTP and
// MCP in household units: each present cell is converted, carries metadata at
// its concrete pointer, and a value carries its series' scale in the read unit.
func TestOutlookPresentationThroughCore(t *testing.T) {
	t.Parallel()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	nats := startCoreNATSServer(t)
	core := startFunctionCore(t, Config{
		HouseholdTimezone:   "UTC",
		HouseholdUnitSystem: "us",
		NATSURL:             nats.ClientURL(),
		SQLitePath:          dbtest.MigratedPath(t),
		Agent:               requiredAgentConfig(t),
	})
	client := newNonPoolingHTTPClient(t)
	session, err := adapter.Connect(ctx, adapter.Config{
		AdapterID: "simulator", SoftwareName: "outlook-journey", SoftwareVersion: "1", NATSURL: nats.ClientURL(),
	})
	require.NoError(t, err)
	binding, err := session.Register(ctx, adapter.Registration{
		BindingKey: "outlook",
		Device:     adapter.DeviceDescriptor{Name: "Outlook source", Kind: "sensor"},
		Entities: []adapter.EntityDescriptor{{
			Key: "outlook", ExternalID: "outlook", Name: "Outlook",
			Type: "hearth.dailyoutlook/v1", Support: json.RawMessage(outlookJourneySupport),
		}},
	})
	require.NoError(t, err)
	entity := string(bindingEntityID(t, binding, "outlook"))
	_, err = session.PublishObservation(ctx, adapter.Observation{
		EntityID: entity,
		Value: json.RawMessage(
			`{"periods":[{"date":"2026-12-01","values":{"ragweed_pollen":4,"heat":35},"details":{"ragweed_pollen":120}},{"date":"2026-12-02","values":{"heat":10}}]}`,
		),
		AdapterReceivedAt: time.Now().UTC().Format(time.RFC3339Nano),
	})
	require.NoError(t, err)

	type reading struct {
		Value float64          `json:"value"`
		Unit  string           `json:"unit"`
		Scale *json.RawMessage `json:"scale"`
	}
	type period struct {
		Date    string             `json:"date"`
		Values  map[string]reading `json:"values"`
		Details map[string]reading `json:"details"`
	}
	var detail struct {
		State *struct {
			Display struct {
				Periods []period `json:"periods"`
			} `json:"display"`
			Canonical struct {
				Periods []period `json:"periods"`
			} `json:"canonical"`
		} `json:"state"`
	}
	var raw []byte
	require.Eventually(t, func() bool {
		raw = successfulFunctionCoreRequest(t, client, core, http.MethodGet, "/v1/entities/"+entity, "")
		require.NoError(t, json.Unmarshal(raw, &detail))
		return detail.State != nil
	}, 5*time.Second, 10*time.Millisecond)
	display := detail.State.Display.Periods
	require.Len(t, display, 2)
	require.InDelta(t, 4, display[0].Values["ragweed_pollen"].Value, 0)
	require.NotNil(t, display[0].Values["ragweed_pollen"].Scale)
	require.InDelta(t, 120, display[0].Details["ragweed_pollen"].Value, 0)
	require.Equal(t, "/m³", display[0].Details["ragweed_pollen"].Unit)
	require.Nil(t, display[0].Details["ragweed_pollen"].Scale)
	require.InDelta(t, 95, display[0].Values["heat"].Value, 1e-9)
	require.Equal(t, "[degF]", display[0].Values["heat"].Unit)
	require.InDelta(t, 50, display[1].Values["heat"].Value, 1e-9)
	require.NotContains(t, display[1].Values, "ragweed_pollen")
	require.InDelta(t, 35, detail.State.Canonical.Periods[0].Values["heat"].Value, 0)
	require.Equal(t, "Cel", detail.State.Canonical.Periods[0].Values["heat"].Unit)

	mcp := connectAutomationFunctionsMCP(t, core)
	var mcpRead struct {
		State struct {
			Value struct {
				Periods []struct {
					Values map[string]float64 `json:"values"`
				} `json:"periods"`
			} `json:"value"`
		} `json:"state"`
		Quantities map[string]devices.QuantityMetadata `json:"quantities"`
	}
	require.NoError(
		t,
		json.Unmarshal(automationFunctionsMCP(t, mcp, "get_entity", `{"entity_id":"`+entity+`"}`), &mcpRead),
	)
	require.InDelta(t, 95, mcpRead.State.Value.Periods[0].Values["heat"], 1e-9)
	require.Len(t, mcpRead.Quantities, 4)
	heat := mcpRead.Quantities["/periods/0/values/heat"]
	require.Equal(t, "[degF]", heat.Unit)
	require.NotNil(t, heat.Scale)
	require.InDelta(t, 86, heat.Scale.Bands[1].From, 1e-9, "band starts follow the household unit")
	require.Contains(t, mcpRead.Quantities, "/periods/0/details/ragweed_pollen")
	require.NotContains(t, mcpRead.Quantities, "/periods/1/values/ragweed_pollen")

	require.NoError(t, session.Close())
	core.stop()
	core.join(t)
}
