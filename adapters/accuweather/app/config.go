// Package accuweather assembles the AccuWeather allergy companion process.
package accuweather

import (
	"errors"
	"fmt"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	allergy "github.com/mholtzscher/hearth/adapters/accuweather/provider"
)

// SoftwareName identifies the executable in Adapter Session and process records.
const SoftwareName = "hearth-adapter-accuweather"

type LocationConfig struct {
	Name      string   `yaml:"name"`
	Latitude  *float64 `yaml:"latitude"`
	Longitude *float64 `yaml:"longitude"`
}

type Config struct {
	AdapterID    string         `yaml:"adapter_id"`
	NATSURL      string         `yaml:"nats_url"`
	Location     LocationConfig `yaml:"location"`
	PollInterval *time.Duration `yaml:"poll_interval"`
}

const (
	maximumSecretBytes  = 4096
	defaultPollInterval = time.Hour
)

func (c Config) Validate() error {
	if err := validateAdapterID(c.AdapterID); err != nil {
		return err
	}
	if err := validateNATSURL(c.NATSURL); err != nil {
		return err
	}
	_, err := c.runtimeConfig()
	return err
}

func validateAdapterID(value string) error {
	pattern := regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,62}$`)
	if !pattern.MatchString(value) {
		return fmt.Errorf("adapter_id must match %s", pattern.String())
	}
	return nil
}

func validateNATSURL(value string) error {
	parsed, err := url.Parse(value)
	if err != nil {
		return errors.New("nats_url must be a valid absolute nats:// URL")
	}
	if parsed.Scheme != "nats" || parsed.Host == "" {
		return errors.New("nats_url must be an absolute nats:// URL")
	}
	return nil
}

func (c Config) runtimeConfig() (allergy.Config, error) {
	if c.Location.Latitude == nil || c.Location.Longitude == nil {
		return allergy.Config{}, errors.New("latitude and longitude are required")
	}
	interval := defaultPollInterval
	if c.PollInterval != nil {
		interval = *c.PollInterval
	}
	config := allergy.Config{LocationName: strings.TrimSpace(c.Location.Name), Latitude: *c.Location.Latitude,
		Longitude: *c.Location.Longitude, PollInterval: interval}
	return config, config.Validate()
}

// APIKeyVariable names the only source of the AccuWeather API key.
const APIKeyVariable = "HEARTH_ACCUWEATHER_API_KEY" //nolint:gosec // A variable name, not a credential.

// loadAPIKey reads the key once at startup so it never enters serializable
// Config. Errors name only the variable, never its value.
func loadAPIKey() (string, error) {
	key := strings.TrimSpace(os.Getenv(APIKeyVariable))
	if key == "" {
		return "", errors.New(APIKeyVariable + " is required")
	}
	if len(key) > maximumSecretBytes || !utf8.ValidString(key) || strings.ContainsAny(key, "\r\n") {
		return "", errors.New(APIKeyVariable + " must be single-line text of at most 4096 bytes")
	}
	return key, nil
}
