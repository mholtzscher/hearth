//go:build integration

package accuweather_test

import (
	"context"
	"errors"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"reflect"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	accuweatherapp "github.com/mholtzscher/hearth/adapters/accuweather/app"
	allergy "github.com/mholtzscher/hearth/adapters/accuweather/provider"
	devicesapi "github.com/mholtzscher/hearth/internal/modules/devices/httpapi"
	"github.com/mholtzscher/hearth/sdk/adapter"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

type allergySnapshot map[string]devicesapi.EntityBody

func TestBloodAccuWeatherRollback(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_ACCUWEATHER")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	base, broker := coretest.Start(t)
	cfg := journeyConfig(t, broker)
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}

	stop := startGoAllergy(t, cfg)
	initial := allergyEntitiesByName(t, waitAllergyEntities(t, base))
	assertAllergyOutlook(t, initial["Allergy Outlook"])
	stop()

	// Disable one sibling only. A missing mold reading must independently
	// suppress both mold leaves, while grass level and tree still refresh.
	path := "/v1/entities/" + initial["Grass Pollen Count"].ID
	var patched devicesapi.EntityBody
	allergyJSON(t, base, http.MethodPatch, path, `{"enabled":false}`, &patched)
	partial := startBloodForecast(t, binary, string(raw), "partial")
	missing := waitAllergyRefresh(t, base, initial, true)
	assertBloodOutlook(t, missing, true)
	partial()

	throttled := startBloodForecast(t, binary, string(raw), "throttled")
	assertThrottled(t, base, cfg.AdapterID, missing)
	throttled()

	// The provider received the forecast GET. Losing the reply must not replay it.
	noReply := startBloodForecast(t, binary, string(raw), "no-reply")
	waitBloodProviderFailure(t, base, cfg.AdapterID, "provider_unavailable")
	noReply()

	allergyJSON(t, base, http.MethodPatch, path, `{"enabled":true}`, &patched)
	recovery := startBloodForecast(t, binary, string(raw), "complete")
	recovered := waitAllergyRefresh(t, base, missing, false)
	assertBloodOutlook(t, recovered, false)
	assertNoAllergyFunctions(t, base, cfg.AdapterID)
	recovery()

	rollback := startGoAllergy(t, cfg)
	final := waitAllergyRefresh(t, base, recovered, false)
	assertAllergyOutlook(t, final["Allergy Outlook"])
	for name, original := range initial {
		if name != "Allergy Outlook" && final[name].State.Value != original.State.Value {
			t.Errorf("rollback changed %s", name)
		}
	}
	rollback()
}

// Use the Go provider's transport seam so Core and other tests keep their own HTTP clients.
func startGoAllergy(t *testing.T, cfg accuweatherapp.Config) func() {
	t.Helper()
	logger := slog.New(slog.DiscardHandler)
	session, err := adapter.Connect(t.Context(), adapter.Config{
		AdapterID: cfg.AdapterID, SoftwareName: accuweatherapp.SoftwareName,
		SoftwareVersion: "journey", NATSURL: cfg.NATSURL, Logger: logger,
	})
	if err != nil {
		t.Fatal(err)
	}
	closeSession := sync.OnceFunc(func() {
		if closeErr := session.Close(); closeErr != nil {
			t.Error(closeErr)
		}
	})
	t.Cleanup(closeSession)
	instance, err := allergy.New(session, allergy.Config{
		LocationName: cfg.Location.Name, Latitude: *cfg.Location.Latitude,
		Longitude: *cfg.Location.Longitude, PollInterval: *cfg.PollInterval,
	}, syntheticAPIKey, allergyProviderFixture(t, new(atomic.Bool)), logger)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	done := make(chan error, 1)
	go func() { done <- instance.Run(ctx) }()
	stop := sync.OnceFunc(func() {
		cancel()
		select {
		case runErr := <-done:
			if !errors.Is(runErr, context.Canceled) {
				t.Errorf("Go provider exit: %v", runErr)
			}
		case <-time.After(10 * time.Second):
			t.Error("Go provider did not stop")
		}
		closeSession()
	})
	t.Cleanup(stop)
	return stop
}

func startBloodForecast(t *testing.T, binary, config, mode string) func() {
	t.Helper()
	var calls atomic.Int32
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		serveBloodForecast(t, w, r, mode, calls.Add(1))
	})
	provider := bloodtest.NewProvider(t, providerHost, handler)
	env := map[string]string{accuweatherapp.APIKeyVariable: syntheticAPIKey}
	process := bloodtest.Start(t, binary, provider, config, env)
	return func() {
		process.Stop(t)
		output, _ := process.Wait(t)
		assertPrivateOutput(t, output)
		if calls.Load() != 2 {
			t.Errorf("%s: expected one lookup and one forecast", mode)
		}
		if mode == "no-reply" {
			return // Only HTTP requests count against quota.
		}
		want := int64(1)
		if mode == "partial" {
			want = 2
		}
		if got, rejected := provider.Connections(); got != want || rejected != 0 {
			t.Errorf("%s: CONNECTs: %d accepted, %d rejected; want %d and 0", mode, got, rejected, want)
		}
	}
}

func serveBloodForecast(t *testing.T, w http.ResponseWriter, r *http.Request, mode string, call int32) {
	t.Helper()
	if r.Method != http.MethodGet || r.Header.Get("Authorization") != "Bearer "+syntheticAPIKey ||
		r.Header.Get("Accept") != "application/json" {
		t.Error("unexpected provider method or headers")
	}
	w.Header().Set("Content-Type", "application/json")
	switch call {
	case 1:
		if r.URL.Path != "/locations/v1/cities/geoposition/search" || r.URL.Query().Encode() != "q=45.42%2C-75.69" {
			t.Error("unexpected geoposition lookup")
		}
		if mode == "partial" {
			w.Header().Set("Connection", "close")
		}
		_, _ = io.WriteString(w, `{"Key":"55487"}`)
	case 2:
		if r.URL.Path != "/forecasts/v1/daily/5day/55487" ||
			r.URL.Query().Encode() != "details=true&language=en-us" {
			t.Error("unexpected daily forecast query")
		}
		switch mode {
		case "no-reply":
			panic(http.ErrAbortHandler)
		case "throttled":
			w.Header().Set("Retry-After", "3600")
			http.Error(w, privateResponse, http.StatusTooManyRequests)
			return
		}
		_, _ = io.WriteString(w, fiveDayAllergyForecast(mode == "partial"))
	default:
		t.Error("unexpected extra provider call")
		w.WriteHeader(http.StatusBadRequest)
	}
}

func fiveDayAllergyForecast(partial bool) string {
	today := time.Now().UTC()
	days := make([]string, 5)
	for i := range days {
		mold := `,{"Name":"Mold","Value":325,"Category":"High","CategoryValue":3}`
		if partial && i == 0 {
			mold = ""
		}
		days[i] = fmt.Sprintf(`{"Date":"%sT07:00:00+00:00","AirAndPollen":[
			{"Name":"AirQuality","Value":42,"Category":"Moderate","CategoryValue":2},
			{"Name":"Tree","Value":%d,"Category":"Extreme","CategoryValue":5},
			{"Name":"Grass","Value":10,"Category":"Moderate","CategoryValue":2},
			{"Name":"Ragweed","Value":0,"Category":"Low","CategoryValue":1}%s]}`,
			today.AddDate(0, 0, i).Format(time.DateOnly), 200+i, mold)
	}
	return `{"DailyForecasts":[` + strings.Join(days, ",") + `]}`
}

func waitAllergyRefresh(t *testing.T, base string, before allergySnapshot, partial bool) allergySnapshot {
	t.Helper()
	var page devicesapi.EntityCollectionBody
	waitAllergyCondition(t, func() bool {
		page = devicesapi.EntityCollectionBody{}
		allergyJSON(t, base, http.MethodGet, "/v1/entities?units=canonical", "", &page)
		if len(page.Items) != 10 {
			return false
		}
		for _, e := range page.Items {
			if !allergyRefreshed(t, e, before[e.Name], partial) {
				return false
			}
		}
		return true
	})
	return allergyEntitiesByName(t, page.Items)
}

func assertBloodOutlook(t *testing.T, got allergySnapshot, partial bool) {
	t.Helper()
	want := map[string]float64{
		"Tree Pollen Level": 5, "Tree Pollen Count": 200, "Grass Pollen Level": 2, "Grass Pollen Count": 10,
		"Ragweed Pollen Level": 1, "Ragweed Pollen Count": 0,
		"Mold Level": 3, "Mold Count": 325, "Air Quality Level": 2,
	}
	if partial {
		want["Grass Pollen Count"], want["Mold Level"], want["Mold Count"] = 3, 2, 250
	}
	for name, value := range want {
		e := got[name]
		if e.State == nil || e.State.Value != value || e.Type != "hearth.numericsensor/v1" {
			t.Fatalf("unexpected reading for %s: %+v", name, e.State)
		}
	}
	tree, air := got["Tree Pollen Level"].Quantities[""].Scale, got["Air Quality Level"].Quantities[""].Scale
	if tree == nil || len(tree.Bands) != 5 || tree.Bands[4].Words != "Extreme" ||
		air == nil || len(air.Bands) != 6 || air.Bands[5].Words != "Hazardous" {
		t.Fatal("incorrect category scales")
	}
	outlook := got["Allergy Outlook"]
	periods := outlook.State.Value.(map[string]any)["periods"].([]any)
	if len(periods) != 5 {
		t.Fatalf("got %d forecast days", len(periods))
	}
	first, err := time.Parse(time.DateOnly, periods[0].(map[string]any)["date"].(string))
	if err != nil {
		t.Fatal(err)
	}
	for i, day := range periods {
		values := map[string]any{"tree_pollen": 5.0, "grass_pollen": 2.0, "ragweed_pollen": 1.0, "air_quality": 2.0}
		details := map[string]any{"tree_pollen": float64(200 + i), "grass_pollen": 10.0, "ragweed_pollen": 0.0}
		if !partial || i > 0 {
			values["mold"], details["mold"] = 3.0, 325.
		}
		expected := map[string]any{
			"date": first.AddDate(0, 0, i).Format(time.DateOnly), "values": values, "details": details,
		}
		if !reflect.DeepEqual(day, expected) {
			t.Errorf("day %d: got %+v, want %+v", i, day, expected)
		}
	}
}

func allergyRefreshed(t *testing.T, e, old devicesapi.EntityBody, partial bool) bool {
	t.Helper()
	if e.ID != old.ID || e.DeviceID != old.DeviceID || e.AdapterID != old.AdapterID ||
		e.Type != old.Type || e.AdapterName != old.AdapterName || !reflect.DeepEqual(e.Support, old.Support) {
		t.Fatalf("identity or descriptor changed for %q", e.Name)
	}
	mold := partial && strings.HasPrefix(e.Name, "Mold ")
	disabled := partial && e.Name == "Grass Pollen Count"
	if e.State == nil || e.Enabled == disabled {
		return false
	}
	if mold || disabled {
		if e.State.ObservationID != old.State.ObservationID {
			t.Fatalf("%s replaced retained evidence", e.Name)
		}
	} else if e.State.ObservationID == old.State.ObservationID {
		return false
	}
	if mold {
		reason := e.Availability.Reason
		if e.Availability.Status != "unavailable" || reason == nil ||
			reason.Code != "adapter.hearth-adapter-accuweather.level_unavailable" {
			return false
		}
	} else if e.Availability.Status != "available" {
		return false
	}
	return true
}
