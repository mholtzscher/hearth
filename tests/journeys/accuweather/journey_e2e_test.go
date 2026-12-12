//go:build integration

package accuweather_test

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	accuweatherapp "github.com/mholtzscher/hearth/adapters/accuweather/app"
	"github.com/mholtzscher/hearth/internal/app/hearthd"
	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	devicesapi "github.com/mholtzscher/hearth/internal/modules/devices/httpapi"
	"github.com/mholtzscher/hearth/internal/platform/db/dbtest"
	"github.com/mholtzscher/hearth/internal/platform/nats/natstest"
)

const (
	syntheticAPIKey = "synthetic-allergy-key"
	providerHost    = "dataservice.accuweather.com"
)

type roundTripFunc func(*http.Request) (*http.Response, error)

func (f roundTripFunc) RoundTrip(r *http.Request) (*http.Response, error) { return f(r) }

// journeyTransport sends the vendor calls to the synthetic provider and keeps
// Core's loopback traffic on the process transport. Anything else is refused so
// a mistaken destination cannot reach an external service.
type journeyTransport struct {
	previous http.RoundTripper
	provider http.RoundTripper
}

func (t journeyTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	if r.URL.Scheme == "https" && r.URL.Host == providerHost {
		return t.provider.RoundTrip(r)
	}
	switch r.URL.Hostname() {
	case "127.0.0.1", "localhost", "::1":
		return t.previous.RoundTrip(r)
	default:
		return nil, fmt.Errorf("journey blocked external request to %s", r.URL.Redacted())
	}
}

// installProviderTransport replaces the default transport because the exported
// adapter Run constructs its vendor client without a transport parameter. It is
// installed before Core starts and restored after Core and the companion stop.
//
//nolint:reassign // Temporarily replaces the process-wide transport for this journey.
func installProviderTransport(t *testing.T, provider http.RoundTripper) {
	t.Helper()
	previous := http.DefaultTransport
	http.DefaultTransport = journeyTransport{previous: previous, provider: provider}
	t.Cleanup(func() { http.DefaultTransport = previous })
}

// This is a public production-Core journey, not a hand-assembled module fixture.
func TestAllergyCompanionCoreJourney(t *testing.T) {
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	t.Setenv(accuweatherapp.APIKeyVariable, syntheticAPIKey)
	var withoutMold atomic.Bool
	installProviderTransport(t, allergyProviderFixture(t, &withoutMold))
	coreURL, brokerURL := startAllergyCore(t)
	config := journeyConfig(t, brokerURL)

	stop, join := startAllergyCompanion(t, config)
	byName := allergyEntitiesByName(t, waitAllergyEntities(t, coreURL))
	level := byName["Tree Pollen Level"]
	if level.Type != "hearth.numericsensor/v1" || level.State.Value != 4.0 ||
		level.Support["state"].(map[string]any)["quantity_kind"] != "category_level" {
		t.Fatalf("tree level: %+v", level)
	}
	// The level's scale names it; there is no separate category Entity.
	if scale := level.Quantities[""].Scale; scale == nil || len(scale.Bands) != 5 ||
		scale.Bands[3].Words != "Very high" {
		t.Fatalf("tree level scale: %+v", level.Quantities[""])
	}
	if _, published := byName["Tree Pollen"]; published {
		t.Fatal("a category Entity is still published")
	}
	// The canonical read keeps plain formatting; display precision is a household-read rule.
	if count := byName["Tree Pollen Count"]; count.State.Value != 120.0 || count.Quantities[""].Unit != "/m³" {
		t.Fatalf("tree count: %+v", count)
	}
	if _, published := byName["Air Quality Count"]; published {
		t.Fatal("air quality has a count Entity")
	}
	if aq := byName["Air Quality Level"]; aq.State.Value != 1.0 {
		t.Fatalf("air quality level: %+v", aq)
	}
	assertAllergyOutlook(t, byName["Allergy Outlook"])
	assertNoAllergyFunctions(t, coreURL, config.AdapterID)
	stop()
	join()

	// A missing level reports unavailable and keeps the last State instead of zero.
	mold := byName["Mold Level"]
	withoutMold.Store(true)
	stopAgain, joinAgain := startAllergyCompanion(t, config)
	// Stopping the first companion also makes Entities unavailable through Adapter
	// health, so wait for the restarted companion's own report.
	const missing = "adapter.hearth-adapter-accuweather.level_unavailable"
	var after devicesapi.PairedEntityBody
	waitAllergyCondition(t, func() bool {
		allergyJSON(t, coreURL, http.MethodGet, "/v1/entities/"+mold.ID, "", &after)
		return after.Availability.Status == "unavailable" && after.Availability.Reason != nil &&
			after.Availability.Reason.Code == missing
	})
	if after.State == nil || after.State.ObservationID != mold.State.ObservationID {
		t.Fatalf("missing mold changed State: %+v", after.State)
	}
	stopAgain()
	joinAgain()
}

func journeyConfig(t *testing.T, brokerURL string) accuweatherapp.Config {
	t.Helper()
	// Exercise the shipped example before substituting the isolated test broker.
	raw, err := os.ReadFile(filepath.Join("..", "..", "..", "configs", "accuweather.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var cfg accuweatherapp.Config
	if err = yaml.Unmarshal(raw, &cfg); err != nil {
		t.Fatal(err)
	}
	if err = cfg.Validate(); err != nil {
		t.Fatal(err)
	}
	cfg.NATSURL = brokerURL
	return cfg
}

// allergyProviderFixture follows the documented shapes of the geoposition
// search and 5-day daily forecast with details=true. It also asserts the
// production vendor entry: host, credential header, and request paths.
func allergyProviderFixture(t *testing.T, withoutMold *atomic.Bool) http.RoundTripper {
	t.Helper()
	return roundTripFunc(func(r *http.Request) (*http.Response, error) {
		if r.URL.Scheme != "https" || r.URL.Host != providerHost {
			return nil, fmt.Errorf("vendor request reached %s", r.URL.Redacted())
		}
		if got := r.Header.Get("Authorization"); got != "Bearer "+syntheticAPIKey {
			return nil, fmt.Errorf("vendor credential = %q", got)
		}
		if got := r.Header.Get("Accept"); got != "application/json" {
			return nil, fmt.Errorf("vendor Accept = %q", got)
		}
		if strings.HasPrefix(r.URL.Path, "/locations/") {
			if got := r.URL.Query().Get("q"); got != "45.42,-75.69" {
				return nil, fmt.Errorf("vendor location query = %q", got)
			}
			return allergyResponse(http.StatusOK, `{"Key":"55487","LocalizedName":"Ottawa"}`), nil
		}
		if r.URL.Path != "/forecasts/v1/daily/5day/55487" {
			return nil, fmt.Errorf("vendor forecast path = %q", r.URL.Path)
		}
		if got := r.URL.Query().Get("details"); got != "true" {
			return nil, fmt.Errorf("vendor details = %q", got)
		}
		if got := r.URL.Query().Get("language"); got != "en-us" {
			return nil, fmt.Errorf("vendor language = %q", got)
		}
		entries := []string{
			`{"Name":"AirQuality","Value":41,"Category":"Good","CategoryValue":1,"Type":"Ozone"}`,
			`{"Name":"Grass","Value":3,"Category":"Low","CategoryValue":1}`,
			`{"Name":"Ragweed","Value":0,"Category":"Low","CategoryValue":1}`,
			`{"Name":"Tree","Value":120,"Category":"High","CategoryValue":4}`,
		}
		if !withoutMold.Load() {
			entries = append(entries, `{"Name":"Mold","Value":250,"Category":"Moderate","CategoryValue":2}`)
		}
		today := time.Now().UTC()
		day := func(at time.Time) string {
			return `{"Date":"` + at.Format("2006-01-02") + `T07:00:00+00:00","AirAndPollen":[` +
				strings.Join(entries, ",") + `]}`
		}
		return allergyResponse(http.StatusOK,
			`{"DailyForecasts":[`+day(today)+`,`+day(today.AddDate(0, 0, 1))+`]}`), nil
	})
}

func allergyEntitiesByName(t *testing.T, entities []devicesapi.EntityBody) map[string]devicesapi.EntityBody {
	t.Helper()
	byName := make(map[string]devicesapi.EntityBody, len(entities))
	for _, entity := range entities {
		if entity.DeviceID != entities[0].DeviceID {
			t.Fatalf("Entities belong to different Devices: %+v", entities)
		}
		byName[entity.Name] = entity
	}
	return byName
}

// assertAllergyOutlook reads the outlook as Core serves it: canonical values
// from today, and per-cell metadata whose values carry the series scale.
func assertAllergyOutlook(t *testing.T, outlook devicesapi.EntityBody) {
	t.Helper()
	if outlook.Type != "hearth.dailyoutlook/v1" || outlook.State == nil {
		t.Fatalf("outlook: %+v", outlook)
	}
	encoded, err := json.Marshal(outlook.State.Value)
	if err != nil {
		t.Fatal(err)
	}
	var state struct {
		Periods []struct {
			Values  map[string]float64 `json:"values"`
			Details map[string]float64 `json:"details"`
		} `json:"periods"`
	}
	if err = json.Unmarshal(encoded, &state); err != nil {
		t.Fatal(err)
	}
	if len(state.Periods) == 0 || state.Periods[0].Values["tree_pollen"] != 4 ||
		state.Periods[0].Details["tree_pollen"] != 120 || state.Periods[0].Values["air_quality"] != 1 {
		t.Fatalf("outlook State: %s", encoded)
	}
	tree := outlook.Quantities["/periods/0/values/tree_pollen"]
	if tree.Scale == nil || tree.Scale.Bands[3].Words != "Very high" {
		t.Fatalf("outlook tree metadata: %+v", tree)
	}
	if count := outlook.Quantities["/periods/0/details/tree_pollen"]; count.Unit != "/m³" || count.Scale != nil {
		t.Fatalf("outlook tree count metadata: %+v", count)
	}
}

// assertNoAllergyFunctions checks that the companion offers no Adapter Functions.
func assertNoAllergyFunctions(t *testing.T, coreURL, adapterID string) {
	t.Helper()
	var functions adaptersapi.FunctionCollectionBody
	allergyJSON(t, coreURL, http.MethodGet, "/v1/adapters/"+adapterID+"/functions", "", &functions)
	if len(functions.Items) != 0 {
		t.Fatalf("functions = %+v", functions.Items)
	}
}

func allergyResponse(status int, body string) *http.Response {
	return &http.Response{StatusCode: status, Header: make(http.Header), Body: io.NopCloser(strings.NewReader(body))}
}

func startAllergyCore(t *testing.T) (string, string) {
	t.Helper()
	broker := natstest.StartServer(t)
	listener, err := (&net.ListenConfig{}).Listen(t.Context(), "tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	address := listener.Addr().String()
	if err = listener.Close(); err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	databasePath := dbtest.MigratedPath(t)
	go func() {
		done <- hearthd.Run(ctx, hearthd.Config{HouseholdTimezone: "UTC", HTTPAddr: address,
			NATSURL: broker.ClientURL(), SQLitePath: databasePath}, slog.New(slog.DiscardHandler))
	}()
	t.Cleanup(func() {
		cancel()
		select {
		case runErr := <-done:
			if runErr != nil {
				t.Error(runErr)
			}
		case <-time.After(20 * time.Second):
			t.Error("Core failed to join")
		}
	})
	base := "http://" + address
	waitAllergyCondition(t, func() bool {
		status, _, requestErr := allergyRequest(t.Context(), base, http.MethodGet, "/readyz", "")
		return requestErr == nil && status == http.StatusOK
	})
	return base, broker.ClientURL()
}

func startAllergyCompanion(t *testing.T, config accuweatherapp.Config) (context.CancelFunc, func()) {
	t.Helper()
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan struct{})
	var result error
	go func() {
		result = accuweatherapp.Run(ctx, config, slog.New(slog.DiscardHandler))
		close(done)
	}()
	join := func() {
		t.Helper()
		select {
		case <-done:
			if result != nil {
				t.Error(result)
			}
		case <-time.After(10 * time.Second):
			t.Error("companion failed to join")
		}
	}
	t.Cleanup(func() { cancel(); join() })
	return cancel, join
}

func waitAllergyCondition(t *testing.T, ready func() bool) {
	t.Helper()
	deadline := time.NewTimer(20 * time.Second)
	defer deadline.Stop()
	ticker := time.NewTicker(10 * time.Millisecond)
	defer ticker.Stop()
	for !ready() {
		select {
		case <-ticker.C:
		case <-deadline.C:
			t.Fatal("allergy journey condition timed out")
		}
	}
}

func allergyRequest(ctx context.Context, base, method, path, body string) (int, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	request, err := http.NewRequestWithContext(ctx, method, base+path, strings.NewReader(body))
	if err != nil {
		return 0, nil, err
	}
	request.Header.Set("Content-Type", "application/json")
	response, err := http.DefaultClient.Do(request)
	if err != nil {
		return 0, nil, err
	}
	defer response.Body.Close()
	data, err := io.ReadAll(response.Body)
	return response.StatusCode, data, err
}

func allergyJSON(t *testing.T, base, method, path, body string, target any) {
	t.Helper()
	status, data, err := allergyRequest(t.Context(), base, method, path, body)
	if err != nil || status != http.StatusOK {
		t.Fatalf("%s %s: %d %s %v", method, path, status, data, err)
	}
	if err = json.Unmarshal(data, target); err != nil {
		t.Fatal(err)
	}
}

func waitAllergyEntities(t *testing.T, base string) []devicesapi.EntityBody {
	t.Helper()
	var page struct {
		Items []devicesapi.EntityBody `json:"items"`
	}
	waitAllergyCondition(t, func() bool {
		allergyJSON(t, base, http.MethodGet, "/v1/entities?units=canonical", "", &page)
		if len(page.Items) != 10 {
			return false
		}
		for _, entity := range page.Items {
			if entity.State == nil || entity.Availability.Status != "available" {
				return false
			}
		}
		return true
	})
	return page.Items
}
