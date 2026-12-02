// Package accuweather implements the AccuWeather allergy provider boundary.
package accuweather

import (
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"
)

type Config struct {
	LocationName string
	Latitude     float64
	Longitude    float64
	PollInterval time.Duration
}

// Validate checks the runtime configuration independently of application decoding.
func (c Config) Validate() error {
	if !utf8.ValidString(c.LocationName) || strings.TrimSpace(c.LocationName) != c.LocationName ||
		utf8.RuneCountInString(c.LocationName) < 1 ||
		utf8.RuneCountInString(c.LocationName) > 128 {
		return errors.New("invalid location name")
	}
	if math.IsNaN(c.Latitude) || math.IsInf(c.Latitude, 0) || c.Latitude < -90 || c.Latitude > 90 ||
		math.IsNaN(c.Longitude) ||
		math.IsInf(c.Longitude, 0) ||
		c.Longitude < -180 ||
		c.Longitude > 180 {
		return errors.New("invalid coordinates")
	}
	if c.PollInterval < 15*time.Minute || c.PollInterval > 24*time.Hour {
		return errors.New("invalid poll interval")
	}
	return nil
}

// Level is one item's AccuWeather category on a forecast day. Count is the
// provider's particles per cubic metre, absent for air quality or when invalid.
type Level struct {
	Level    int
	Category string
	Count    *int
}

// AllergyDay holds the levels AccuWeather reported for one local calendar day,
// keyed by each item's field, which is also its outlook series key. Unreported
// items are absent.
type AllergyDay struct {
	Date   string
	Levels map[string]Level
}

// AllergyForecast is one response's days in date order from today; startsToday
// is false when the provider has no day for today.
type AllergyForecast struct {
	RetrievedAt time.Time
	Days        []AllergyDay
	startsToday bool
}

// todayLevels returns today's levels, or nil when the forecast has no day for today.
func (f AllergyForecast) todayLevels() map[string]Level {
	if !f.startsToday {
		return nil
	}
	return f.Days[0].Levels
}
