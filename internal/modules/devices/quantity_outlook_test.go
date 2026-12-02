package devices_test

import (
	"encoding/json"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/mholtzscher/hearth/internal/modules/devices"
	"github.com/mholtzscher/hearth/internal/modules/household"
)

const outlookSupport = `{"state":{"series":[
	{"key":"ragweed_pollen","name":"Ragweed","unit":"1","quantity_kind":"category_level","minimum":1,"maximum":5,
	 "scale":{"kind":"category","bands":[{"from":1,"words":"Low","concern":"normal"},{"from":2,"words":"Moderate","concern":"elevated"},{"from":3,"words":"High","concern":"elevated"},{"from":4,"words":"Very high","concern":"high"},{"from":5,"words":"Extreme","concern":"high"}]},
	 "detail":{"name":"Count","unit":"/m³","quantity_kind":"allergen_concentration","minimum":0,"maximum":1000000}},
	{"key":"heat","name":"Heat","unit":"Cel","quantity_kind":"temperature","minimum":-50,"maximum":60,
	 "scale":{"kind":"continuous","bands":[{"from":-50,"words":"Comfortable","concern":"normal"},{"from":30,"words":"Hot","concern":"high"}]}}
]},"operations":{}}`

func TestOutlookPresentationProjectsCellsWithScales(t *testing.T) {
	t.Parallel()
	canonical := `{"periods":[{"date":"2026-12-01","values":{"ragweed_pollen":4,"heat":35},"details":{"ragweed_pollen":120}},{"date":"2026-12-02","values":{"heat":10}}]}`
	for _, test := range []struct {
		system        household.UnitSystem
		heat, hotFrom float64
		heatUnit      string
		secondDayHeat float64
	}{
		{household.UnitSystemUS, 95, 86, "[degF]", 50},
		{household.UnitSystemMetric, 35, 30, "Cel", 10},
	} {
		t.Run(string(test.system), func(t *testing.T) {
			t.Parallel()
			view := quantityView(devices.EntityTypeDailyoutlookV1, outlookSupport, canonical)
			presenter := devices.NewPresenter(test.system, devices.TableConverter{})
			result, quantities, err := presenter.Entity(view, "")
			require.NoError(t, err)
			var state struct {
				Periods []struct {
					Date    string             `json:"date"`
					Values  map[string]float64 `json:"values"`
					Details map[string]float64 `json:"details"`
				} `json:"periods"`
			}
			require.NoError(t, json.Unmarshal(result.State.Value, &state))
			require.Equal(t, "2026-12-01", state.Periods[0].Date)
			require.InDelta(t, 4, state.Periods[0].Values["ragweed_pollen"], 1e-10)
			require.InDelta(t, test.heat, state.Periods[0].Values["heat"], 1e-10)
			require.InDelta(t, 120, state.Periods[0].Details["ragweed_pollen"], 1e-10)
			require.InDelta(t, test.secondDayHeat, state.Periods[1].Values["heat"], 1e-10)
			require.Nil(t, state.Periods[1].Details)

			require.Len(t, quantities, 4)
			ragweed := quantities["/periods/0/values/ragweed_pollen"]
			require.Equal(t, "1", ragweed.Unit)
			require.Zero(t, ragweed.FractionDigits)
			require.Equal(t, &devices.QuantityExtent{Minimum: 1, Maximum: 5}, ragweed.Range)
			require.NotNil(t, ragweed.Scale)
			require.Equal(t, "Very high", ragweed.Scale.Bands[3].Words)
			count := quantities["/periods/0/details/ragweed_pollen"]
			require.Equal(t, "/m³", count.Unit)
			require.Nil(t, count.Scale)
			heat := quantities["/periods/1/values/heat"]
			require.Equal(t, test.heatUnit, heat.Unit)
			require.InDelta(t, test.hotFrom, heat.Scale.Bands[1].From, 1e-9, "band starts use the read unit")
			require.NotContains(t, quantities, "/periods/1/values/ragweed_pollen")
			require.Equal(t, canonical, string(view.State.Value))

			source, metadata, err := presenter.Entity(view, devices.UnitsCanonical)
			require.NoError(t, err)
			require.Equal(t, canonical, string(source.State.Value))
			require.Equal(t, "Cel", metadata["/periods/1/values/heat"].Unit)
			require.InDelta(t, 30, metadata["/periods/1/values/heat"].Scale.Bands[1].From, 1e-9)
			for path := range quantities {
				require.Contains(t, metadata, path, "canonical and household metadata use identical paths")
			}
		})
	}
}

func TestOutlookPresentationWithoutStateHasNoMetadata(t *testing.T) {
	t.Parallel()
	presenter := devices.NewPresenter(household.UnitSystemUS, devices.TableConverter{})
	result, metadata, err := presenter.Entity(quantityView(devices.EntityTypeDailyoutlookV1, outlookSupport, ""), "")
	require.NoError(t, err)
	require.Nil(t, result.State)
	require.Empty(t, metadata)
}
