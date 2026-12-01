package accuweather //nolint:testpackage // Verifies API key loading and pre-network assembly validation.

import (
	"context"
	"errors"
	"log/slog"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"gopkg.in/yaml.v3"
)

func validConfig() Config {
	zero := 0.0
	return Config{AdapterID: "accuweather-home", NATSURL: "nats://127.0.0.1:4222",
		Location: LocationConfig{Name: " Home Allergy ", Latitude: &zero, Longitude: &zero}}
}

func TestConfigDefaultsPresenceAndBounds(t *testing.T) {
	t.Parallel()
	config := validConfig()
	if err := config.Validate(); err != nil {
		t.Fatal(err)
	}
	runtime, err := config.runtimeConfig()
	if err != nil || runtime.PollInterval != time.Hour || runtime.LocationName != "Home Allergy" ||
		runtime.Latitude != 0 {
		t.Fatalf("runtime: %+v %v", runtime, err)
	}
	for _, change := range []func(*Config){
		func(c *Config) { c.Location.Latitude = nil }, func(c *Config) { c.Location.Longitude = nil },
		func(c *Config) { n := math.Inf(1); c.Location.Latitude = &n }, func(c *Config) { interval := time.Minute; c.PollInterval = &interval },
		func(c *Config) { c.AdapterID = "bad.id" },
	} {
		bad := validConfig()
		change(&bad)
		if bad.Validate() == nil {
			t.Fatal("accepted invalid config")
		}
	}
	var decoded Config
	if err = yaml.Unmarshal(
		[]byte(
			"adapter_id: weather\nnats_url: nats://127.0.0.1:4222\nlocation:\n  name: Home\n  latitude: 0\n  longitude: 0\npoll_interval: 30m\n",
		),
		&decoded,
	); err != nil {
		t.Fatal(err)
	}
	if decoded.Validate() != nil || decoded.PollInterval == nil || *decoded.PollInterval != 30*time.Minute {
		t.Fatal(decoded)
	}
}

// Environment mutations keep these tests serial.
func TestAPIKeyEnvironmentAndPreflightSafety(t *testing.T) {
	for _, input := range []string{"", " \t", "first\nsecond", strings.Repeat("x", maximumSecretBytes+1),
		string([]byte{0xff})} {
		t.Setenv(APIKeyVariable, input)
		err := Run(t.Context(), validConfig(), slog.New(slog.DiscardHandler))
		if err == nil || !strings.Contains(err.Error(), APIKeyVariable) ||
			(strings.TrimSpace(input) != "" && strings.Contains(err.Error(), strings.TrimSpace(input))) {
			t.Fatalf("unsafe or absent preflight failure for %q: %v", input, err)
		}
	}
	t.Setenv(APIKeyVariable, " test-key\n")
	if key, err := loadAPIKey(); err != nil || key != "test-key" {
		t.Fatal(key, err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	cancel()
	if err := Run(ctx, validConfig(), nil); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
}

// Static validation must not depend on the process credential.
func TestConfigValidationDoesNotReadAPIKey(t *testing.T) {
	t.Setenv(APIKeyVariable, "")
	if err := validConfig().Validate(); err != nil {
		t.Fatal(err)
	}
}

func TestExplicitZeroPollIntervalIsRejected(t *testing.T) {
	t.Parallel()
	config := validConfig()
	if err := yaml.Unmarshal([]byte("poll_interval: 0s\n"), &config); err != nil {
		t.Fatal(err)
	}
	if err := config.Validate(); err == nil {
		t.Fatal("explicit zero interval accepted")
	}
}

func TestExampleConfigIsValid(t *testing.T) {
	t.Parallel()
	example, err := os.ReadFile(filepath.Join("..", "..", "..", "configs", "accuweather.example.yaml"))
	if err != nil {
		t.Fatal(err)
	}
	var config Config
	if err = yaml.Unmarshal(example, &config); err != nil {
		t.Fatal(err)
	}
	if err = config.Validate(); err != nil {
		t.Fatal(err)
	}
}
