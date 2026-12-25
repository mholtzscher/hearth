//go:build integration

package accuweather_test

import (
	"net/http"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"

	accuweatherapp "github.com/mholtzscher/hearth/adapters/accuweather/app"
	adaptersapi "github.com/mholtzscher/hearth/internal/modules/adapters/httpapi"
	devicesapi "github.com/mholtzscher/hearth/internal/modules/devices/httpapi"
	"github.com/mholtzscher/hearth/tests/journeys/internal/bloodtest"
	"github.com/mholtzscher/hearth/tests/journeys/internal/coretest"
)

const privateResponse = "synthetic-private-provider-body"

func TestBloodAccuWeatherRejectsConfigBeforeClaim(t *testing.T) {
	binary := bloodtest.Binary(t, "HEARTH_BLOOD_ACCUWEATHER")
	t.Setenv("HEARTH_OPENAI_API_KEY", "synthetic-unused-model-key")
	base, broker := coretest.Start(t)
	cfg := journeyConfig(t, broker)
	interval := 14 * time.Minute
	cfg.PollInterval = &interval
	raw, err := yaml.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	provider := bloodtest.NewProvider(t, providerHost, http.NotFoundHandler())
	env := map[string]string{accuweatherapp.APIKeyVariable: syntheticAPIKey}
	output, exitErr := bloodtest.Start(t, binary, provider, string(raw), env).Wait(t)
	assertPrivateOutput(t, output)
	if exitErr == nil || !strings.Contains(strings.ReplaceAll(output, "_", " "), "poll interval") {
		t.Fatal("expected a poll_interval startup error")
	}
	if accepted, rejected := provider.Connections(); accepted+rejected != 0 {
		t.Fatal("invalid configuration reached the provider")
	}
	var page adaptersapi.AdapterCollectionBody
	allergyJSON(t, base, http.MethodGet, "/v1/adapters", "", &page)
	for _, item := range page.Items {
		if item.ID == cfg.AdapterID {
			t.Fatal("invalid configuration claimed an adapter")
		}
	}
}

func assertPrivateOutput(t *testing.T, output string) {
	t.Helper()
	// Wait replaces the credential with this marker before exposing output.
	if strings.Contains(output, "[redacted]") || strings.Contains(output, privateResponse) {
		t.Error("adapter emitted a credential or raw provider body")
	}
}

func waitBloodProviderFailure(t *testing.T, base, id, reason string) {
	t.Helper()
	waitAllergyCondition(t, func() bool {
		var instance adaptersapi.AdapterBody
		allergyJSON(t, base, http.MethodGet, "/v1/adapters/"+id, "", &instance)
		health := instance.Health
		return health.Status == "unhealthy" && health.Reason != nil &&
			health.Reason.Code == "adapter.hearth-adapter-accuweather."+reason
	})
}

func assertThrottled(t *testing.T, base, id string, before allergySnapshot) {
	t.Helper()
	waitBloodProviderFailure(t, base, id, "provider_throttled")
	var page devicesapi.EntityCollectionBody
	allergyJSON(t, base, http.MethodGet, "/v1/entities?units=canonical", "", &page)
	if len(page.Items) != len(before) {
		t.Fatal("throttled adapter changed entity inventory")
	}
	for _, e := range page.Items {
		old := before[e.Name]
		if e.ID != old.ID || e.State == nil || e.State.ObservationID != old.State.ObservationID {
			t.Errorf("throttling replaced %s or its state", e.Name)
		}
	}
}
