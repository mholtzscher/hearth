package accuweather //nolint:testpackage // Exercises private Function handlers through the provider seam.

import (
	"context"
	"encoding/json"
	"net/http"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

func TestAllergyForecastFunctionReturnsRequestedDays(t *testing.T) {
	t.Parallel()
	c := testClient(t, &provider{forecast: func() *http.Response {
		return response(http.StatusOK, forecastBody(t, time.Now(), allPollen(), allPollen(), allPollen()))
	}})
	functions := c.functions()
	if len(functions) != 1 || functions[0].Descriptor.Key != "get_allergy_forecast" {
		t.Fatalf("functions = %+v", functions)
	}
	result := functions[0].Handler(t.Context(), adapter.FunctionRequest{Arguments: json.RawMessage(`{"days":2.0}`)})
	succeeded, ok := result.(adapter.FunctionSucceeded)
	if !ok {
		t.Fatalf("result = %#v", result)
	}
	var forecast struct {
		LocationName string `json:"location_name"`
		Days         []struct {
			Date   string           `json:"date"`
			Levels map[string]Level `json:"levels"`
		} `json:"days"`
	}
	if err := json.Unmarshal(succeeded.Result, &forecast); err != nil {
		t.Fatal(err)
	}
	if forecast.LocationName != "Home Allergy" || len(forecast.Days) != 2 ||
		!treeHigh(forecast.Days[0].Levels["tree_pollen"]) || len(forecast.Days[1].Levels) != 5 {
		t.Fatalf("forecast = %s", succeeded.Result)
	}
}

// treeHigh matches the fixture's tree entry: level 4, High, 120 per cubic metre.
func treeHigh(level Level) bool {
	return level.Level == 4 && level.Category == "High" && level.Count != nil && *level.Count == 120
}

func TestAllergyForecastFunctionStartsToday(t *testing.T) {
	t.Parallel()
	stale := allPollen()
	stale[4].CategoryValue, stale[4].Category = 1, "Low"
	c := testClient(t, &provider{forecast: func() *http.Response {
		return response(http.StatusOK, forecastBody(t, time.Now().AddDate(0, 0, -1), stale, allPollen()))
	}})
	result := c.allergyForecast(t.Context(), adapter.FunctionRequest{Arguments: json.RawMessage(`{"days":1}`)})
	succeeded, ok := result.(adapter.FunctionSucceeded)
	if !ok {
		t.Fatalf("result = %#v", result)
	}
	var forecast AllergyForecast
	if err := json.Unmarshal(succeeded.Result, &forecast); err != nil {
		t.Fatal(err)
	}
	today := time.Now().In(time.FixedZone("", -5*60*60)).Format(dateLayout)
	if len(forecast.Days) != 1 || forecast.Days[0].Date != today ||
		!treeHigh(forecast.Days[0].Levels["tree_pollen"]) {
		t.Fatalf("forecast = %s", succeeded.Result)
	}
}

func TestAllergyForecastFunctionFailures(t *testing.T) {
	t.Parallel()
	ok := func() *http.Response { return response(http.StatusOK, forecastBody(t, time.Now(), allPollen())) }
	canceled, cancel := context.WithCancel(t.Context())
	cancel()
	for name, test := range map[string]struct {
		ctx       context.Context
		arguments string
		forecast  func() *http.Response
		want      adapter.FunctionResult
	}{
		"too many days":   {t.Context(), `{"days":6}`, ok, adapter.FunctionNotExecuted{ReasonCode: reasonInvalidArguments}},
		"fractional days": {t.Context(), `{"days":1.5}`, ok, adapter.FunctionNotExecuted{ReasonCode: reasonInvalidArguments}},
		"extra argument": {t.Context(), `{"days":1,"index":"tree"}`, ok,
			adapter.FunctionNotExecuted{ReasonCode: reasonInvalidArguments}},
		"canceled before request": {canceled, `{"days":1}`, ok, adapter.FunctionNotExecuted{ReasonCode: reasonCanceled}},
		"provider failure": {t.Context(), `{"days":1}`,
			func() *http.Response { return response(http.StatusInternalServerError, "") },
			adapter.FunctionFailed{ReasonCode: reasonProviderUnavailable}},
		"plan without details": {t.Context(), `{"days":1}`,
			func() *http.Response { return response(http.StatusOK, forecastBody(t, time.Now(), nil)) },
			adapter.FunctionFailed{ReasonCode: reasonAllergyDataMissing}},
	} {
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			c := testClient(t, &provider{forecast: test.forecast})
			result := c.allergyForecast(test.ctx, adapter.FunctionRequest{Arguments: json.RawMessage(test.arguments)})
			if result != test.want {
				t.Fatalf("result = %#v, want %#v", result, test.want)
			}
		})
	}
}
