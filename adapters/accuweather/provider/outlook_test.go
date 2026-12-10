package accuweather //nolint:testpackage // Observes the SDK seam through the recording session.

import (
	"encoding/json"
	"log/slog"
	"maps"
	"net/http"
	"slices"
	"testing"
	"time"

	"github.com/mholtzscher/hearth/sdk/adapter"
)

func TestRegistrationDescribesTheOutlookSeries(t *testing.T) {
	t.Parallel()
	session := &recordingSession{}
	instance, err := New(session, testConfig(), "secret", &provider{}, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	if _, err = instance.register(t.Context()); err != nil {
		t.Fatal(err)
	}
	entities := session.snapshot().registration.Entities
	index := slices.IndexFunc(entities, func(e adapter.EntityDescriptor) bool { return e.Key == outlookKey })
	if index < 0 {
		t.Fatalf("no outlook in %+v", entities)
	}
	outlook := entities[index]
	if outlook.Name != "Allergy Outlook" || outlook.Type != "hearth.dailyoutlook/v1" ||
		outlook.ExternalID != "location/allergy-outlook" {
		t.Fatalf("outlook = %+v", outlook)
	}
	var support struct {
		State struct {
			Series []struct {
				Key     string          `json:"key"`
				Name    string          `json:"name"`
				Unit    string          `json:"unit"`
				Kind    string          `json:"quantity_kind"`
				Minimum float64         `json:"minimum"`
				Maximum float64         `json:"maximum"`
				Scale   json.RawMessage `json:"scale"`
				Detail  *struct {
					Name string `json:"name"`
					Unit string `json:"unit"`
					Kind string `json:"quantity_kind"`
				} `json:"detail"`
			} `json:"series"`
		} `json:"state"`
	}
	if err = json.Unmarshal(outlook.Support, &support); err != nil {
		t.Fatal(err)
	}
	series := support.State.Series
	keys := make([]string, 0, len(series))
	for _, s := range series {
		keys = append(keys, s.Key)
	}
	if !slices.Equal(keys, []string{"tree_pollen", "grass_pollen", "ragweed_pollen", "mold", "air_quality"}) {
		t.Fatalf("series keys = %v", keys)
	}
	ragweed, air := series[2], series[4]
	if ragweed.Name != "Ragweed Pollen" || ragweed.Unit != "1" || ragweed.Kind != "category_level" ||
		ragweed.Minimum != 1 || ragweed.Maximum != 5 ||
		string(ragweed.Scale) != scaleJSON("Low", "Moderate", "High", "Very high", "Extreme") ||
		ragweed.Detail == nil || ragweed.Detail.Name != "Count" || ragweed.Detail.Unit != "/m³" ||
		ragweed.Detail.Kind != "allergen_concentration" {
		t.Fatalf("ragweed series = %+v", ragweed)
	}
	if air.Name != "Air Quality" || air.Maximum != 6 || air.Detail != nil {
		t.Fatalf("air-quality series = %+v", air)
	}
}

// TestPollPublishesEveryDayAsTheOutlook checks that one forecast request feeds
// the outlook with every day from today, leaving invalid items absent.
func TestPollPublishesEveryDayAsTheOutlook(t *testing.T) {
	t.Parallel()
	tomorrow := slices.DeleteFunc(allPollen(), func(p pollenEntry) bool { return p.Name == "Mold" })
	tomorrow[3].Value = -1 // Tree: a valid level with an invalid count.
	body := forecastBody(t, time.Now(), allPollen(), tomorrow, nil)
	session := &recordingSession{}
	source := &provider{forecast: func() *http.Response { return response(http.StatusOK, body) }}
	instance, err := New(session, testConfig(), "secret", source, slog.New(slog.DiscardHandler))
	if err != nil {
		t.Fatal(err)
	}
	ids, err := instance.register(t.Context())
	if err != nil {
		t.Fatal(err)
	}
	if err = instance.poll(t.Context(), ids, pollTriggerSchedule); err != nil {
		t.Fatal(err)
	}
	recorded := session.snapshot()
	if source.forecasts.Load() != 1 {
		t.Fatalf("forecast requests = %d, want 1", source.forecasts.Load())
	}
	var published *adapter.Observation
	for index := range recorded.observations {
		if recorded.observations[index].EntityID == ids[outlookKey] {
			published = &recorded.observations[index]
		}
	}
	if published == nil {
		t.Fatal("no outlook Observation")
	}
	var state struct {
		Periods []struct {
			Date    string             `json:"date"`
			Values  map[string]float64 `json:"values"`
			Details map[string]float64 `json:"details"`
		} `json:"periods"`
	}
	if err = json.Unmarshal(published.Value, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Periods) != 3 {
		t.Fatalf("periods = %+v", state.Periods)
	}
	today, next, empty := state.Periods[0], state.Periods[1], state.Periods[2]
	wantToday := map[string]float64{
		"tree_pollen":    4,
		"grass_pollen":   1,
		"ragweed_pollen": 1,
		"mold":           2,
		"air_quality":    1,
	}
	if !maps.Equal(today.Values, wantToday) ||
		!maps.Equal(
			today.Details,
			map[string]float64{"tree_pollen": 120, "grass_pollen": 3, "ragweed_pollen": 0, "mold": 250},
		) {
		t.Fatalf("today = %+v", today)
	}
	if _, mold := next.Values["mold"]; mold || next.Values["tree_pollen"] != 4 {
		t.Fatalf("tomorrow values = %+v", next.Values)
	}
	if _, tree := next.Details["tree_pollen"]; tree {
		t.Fatalf("tomorrow published an invalid count: %+v", next.Details)
	}
	if len(empty.Values) != 0 || empty.Details != nil || empty.Date <= next.Date || next.Date <= today.Date {
		t.Fatalf("periods out of order or not empty: %+v", state.Periods)
	}
	report := slices.IndexFunc(recorded.availability[0], func(r adapter.EntityAvailabilityReport) bool {
		return r.EntityID == ids[outlookKey] && r.Status == adapter.AvailabilityAvailable
	})
	if report < 0 {
		t.Fatalf("outlook not reported available: %+v", recorded.availability[0])
	}
}
