package accuweather //nolint:testpackage // Fixture support for the private provider boundary.

import (
	"encoding/json"
	"io"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

// Synthetic AccuWeather responses follow the documented shapes of the
// geoposition search and 5-day daily forecast with details=true.

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

func testConfig() Config {
	return Config{LocationName: "Home Allergy", Latitude: 45.42, Longitude: -75.69, PollInterval: time.Hour}
}

func testClient(t *testing.T, transport http.RoundTripper) *client {
	t.Helper()
	c, err := newClient(testConfig(), "secret-test-key", transport)
	if err != nil {
		t.Fatal(err)
	}
	return c
}

func response(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

const locationBody = `{"Version":1,"Key":"55487","Type":"City","LocalizedName":"Ottawa"}`

type pollenEntry struct {
	Name          string `json:"Name"`
	Value         int    `json:"Value"`
	Category      string `json:"Category"`
	CategoryValue int    `json:"CategoryValue"`
}

// allPollen is one day's complete AirAndPollen block, including UV, which the
// adapter ignores.
func allPollen() []pollenEntry {
	return []pollenEntry{
		{"AirQuality", 41, "Good", 1},
		{"Grass", 3, "Low", 1},
		{"Mold", 250, "Moderate", 2},
		{"Ragweed", 0, "Low", 1},
		{"Tree", 120, "High", 4},
		{"UVIndex", 2, "Low", 1},
	}
}

// forecastBody returns days starting at first's local date in UTC-5, each with entries.
func forecastBody(t *testing.T, first time.Time, days ...[]pollenEntry) string {
	t.Helper()
	zone := time.FixedZone("", -5*60*60)
	local := first.In(zone)
	start := time.Date(local.Year(), local.Month(), local.Day(), 7, 0, 0, 0, zone)
	type day struct {
		Date         string        `json:"Date"`
		EpochDate    int64         `json:"EpochDate"`
		AirAndPollen []pollenEntry `json:"AirAndPollen,omitempty"`
	}
	wire := struct {
		DailyForecasts []day `json:"DailyForecasts"`
	}{}
	for index, entries := range days {
		at := start.AddDate(0, 0, index)
		wire.DailyForecasts = append(wire.DailyForecasts,
			day{Date: at.Format(time.RFC3339), EpochDate: at.Unix(), AirAndPollen: entries})
	}
	encoded, err := json.Marshal(wire)
	if err != nil {
		t.Fatal(err)
	}
	return string(encoded)
}

// provider routes location and forecast requests and counts each.
type provider struct {
	locations, forecasts atomic.Int32
	forecast             func() *http.Response
}

func (p *provider) RoundTrip(r *http.Request) (*http.Response, error) {
	if strings.HasPrefix(r.URL.Path, "/locations/") {
		p.locations.Add(1)
		return response(http.StatusOK, locationBody), nil
	}
	p.forecasts.Add(1)
	return p.forecast(), nil
}
