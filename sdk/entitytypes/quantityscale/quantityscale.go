// Package quantityscale names the bands of a numeric reading's scale, such as
// pollen levels or the US AQI categories. A scale is presentation: it gives a
// value words and a level of concern without changing admissible State.
package quantityscale

import (
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"strings"
)

// Kind distinguishes whole provider levels from measured values.
type Kind string

const (
	// KindCategory bands are single whole levels, such as pollen 1–5.
	KindCategory Kind = "category"
	// KindContinuous bands each cover a value range up to the next band's start.
	KindContinuous Kind = "continuous"
)

// Concern is how worrying a band is. Hearth chooses its presentation.
type Concern string

const (
	// ConcernNeutral marks a band with no better or worse direction, such as Moist.
	ConcernNeutral  Concern = "neutral"
	ConcernNormal   Concern = "normal"
	ConcernElevated Concern = "elevated"
	ConcernHigh     Concern = "high"
)

// Standard scales Hearth maintains. An adapter names one instead of writing
// its bands, because only the adapter knows which standard a reading follows.
const (
	StandardUSAQI      = "us_aqi"
	StandardEPAPM25    = "epa_pm25_2024"
	StandardWHOUVIndex = "who_uv"
)

// Band starts at From, in the reading's canonical unit, and runs until the
// next band starts. Values below the first band belong to it; the last band is
// open-ended.
type Band struct {
	From    float64 `json:"from"`
	Words   string  `json:"words"`
	Concern Concern `json:"concern"`
}

// Scale is a resolved scale: a standard expanded to its bands, or the bands an
// adapter wrote out. Standard is empty for a written-out scale.
type Scale struct {
	Kind     Kind   `json:"kind"`
	Standard string `json:"standard,omitempty"`
	Bands    []Band `json:"bands"`
}

// declared is the support shape: a standard name, or a kind and its bands.
type declared struct {
	Standard string `json:"standard"`
	Kind     Kind   `json:"kind"`
	Bands    []Band `json:"bands"`
}

type standardScale struct {
	unit  string
	scale Scale
}

// minimumBands is the fewest bands that make a scale.
const minimumBands = 2

// standards returns Hearth's standard scales. Their breakpoints are the
// published values, so they stay literal.
//
//nolint:mnd,goconst // Each band is a published breakpoint and its category name.
func standards() map[string]standardScale {
	return map[string]standardScale{
		// EPA AQI categories (40 CFR Part 58, Appendix G).
		StandardUSAQI: {unit: "index", scale: Scale{Kind: KindContinuous, Bands: []Band{
			{From: 0, Words: "Good", Concern: ConcernNormal},
			{From: 51, Words: "Moderate", Concern: ConcernElevated},
			{From: 101, Words: "Unhealthy for sensitive groups", Concern: ConcernElevated},
			{From: 151, Words: "Unhealthy", Concern: ConcernHigh},
			{From: 201, Words: "Very unhealthy", Concern: ConcernHigh},
			{From: 301, Words: "Hazardous", Concern: ConcernHigh},
		}}},
		// EPA's 2024 24-hour PM2.5 breakpoints, in µg/m³.
		StandardEPAPM25: {unit: "µg/m³", scale: Scale{Kind: KindContinuous, Bands: []Band{
			{From: 0, Words: "Good", Concern: ConcernNormal},
			{From: 9.1, Words: "Moderate", Concern: ConcernElevated},
			{From: 35.5, Words: "Unhealthy for sensitive groups", Concern: ConcernElevated},
			{From: 55.5, Words: "Unhealthy", Concern: ConcernHigh},
			{From: 125.5, Words: "Very unhealthy", Concern: ConcernHigh},
			{From: 225.5, Words: "Hazardous", Concern: ConcernHigh},
		}}},
		// WHO Global Solar UV Index exposure categories.
		StandardWHOUVIndex: {unit: "index", scale: Scale{Kind: KindContinuous, Bands: []Band{
			{From: 0, Words: "Low", Concern: ConcernNormal},
			{From: 3, Words: "Moderate", Concern: ConcernElevated},
			{From: 6, Words: "High", Concern: ConcernElevated},
			{From: 8, Words: "Very high", Concern: ConcernHigh},
			{From: 11, Words: "Extreme", Concern: ConcernHigh},
		}}},
	}
}

// ErrUnknownStandard reports a standard name this version of Hearth does not
// maintain.
var ErrUnknownStandard = errors.New("unknown standard scale")

// Resolve reads a declared scale for a reading in unit, expanding a standard.
// It applies the checks Validate does, except the bounds check, which needs
// the reading's range.
func Resolve(raw json.RawMessage, unit string) (Scale, error) {
	var value declared
	if err := json.Unmarshal(raw, &value); err != nil {
		return Scale{}, fmt.Errorf("decode scale: %w", err)
	}
	if value.Standard != "" {
		if value.Kind != "" || len(value.Bands) > 0 {
			return Scale{}, errors.New("a standard scale cannot also declare its kind or bands")
		}
		standard, ok := standards()[value.Standard]
		if !ok {
			return Scale{}, fmt.Errorf("%w %q", ErrUnknownStandard, value.Standard)
		}
		if standard.unit != unit {
			return Scale{}, fmt.Errorf("standard scale %q needs unit %q, not %q", value.Standard, standard.unit, unit)
		}
		scale := standard.scale
		scale.Standard = value.Standard
		scale.Bands = append([]Band(nil), standard.scale.Bands...)
		return scale, nil
	}
	scale := Scale{Kind: value.Kind, Bands: value.Bands}
	if err := checkBands(scale); err != nil {
		return Scale{}, err
	}
	return scale, nil
}

// Validate checks a declared scale against the reading's unit and declared
// range. A written-out scale's bands must start within the range; a standard
// is Hearth's own and is checked only against the unit.
func Validate(raw json.RawMessage, unit string, minimum, maximum float64) error {
	scale, err := Resolve(raw, unit)
	if err != nil {
		return err
	}
	if scale.Standard != "" {
		return nil
	}
	for _, band := range scale.Bands {
		if band.From < minimum || band.From > maximum {
			return fmt.Errorf(
				"scale band %q starts at %v, outside the range %v to %v",
				band.Words,
				band.From,
				minimum,
				maximum,
			)
		}
	}
	return nil
}

func checkBands(scale Scale) error {
	if scale.Kind != KindCategory && scale.Kind != KindContinuous {
		return fmt.Errorf("unknown scale kind %q", scale.Kind)
	}
	if len(scale.Bands) < minimumBands {
		return errors.New("a scale needs at least two bands")
	}
	for index, band := range scale.Bands {
		if math.IsNaN(band.From) || math.IsInf(band.From, 0) {
			return fmt.Errorf("scale band %q must start at a finite number", band.Words)
		}
		if scale.Kind == KindCategory && band.From != math.Trunc(band.From) {
			return fmt.Errorf("category band %q must start at a whole level", band.Words)
		}
		if index > 0 && band.From <= scale.Bands[index-1].From {
			return fmt.Errorf("scale band %q must start above the band before it", band.Words)
		}
		if strings.TrimSpace(band.Words) == "" {
			return errors.New("every scale band needs words")
		}
	}
	return nil
}

// Bound is a range bound for ValidateSupport: a support path, or a literal
// value when Path is empty.
type Bound struct {
	Path  string
	Value float64
}

// ValidateSupport checks a generated scale reference against the same
// support's unit and range references. An absent scale is valid.
func ValidateSupport(support any, scalePath, unitPath, fixedUnit string, minimum, maximum Bound) error {
	encoded, err := json.Marshal(support)
	if err != nil {
		return fmt.Errorf("encode support: %w", err)
	}
	var object map[string]any
	if decodeErr := json.Unmarshal(encoded, &object); decodeErr != nil {
		return fmt.Errorf("decode support: %w", decodeErr)
	}
	scale, present := lookup(object, scalePath)
	if !present || scale == nil {
		return nil
	}
	raw, err := json.Marshal(scale)
	if err != nil {
		return fmt.Errorf("encode scale: %w", err)
	}
	unit := fixedUnit
	if unitPath != "" {
		value, found := lookup(object, unitPath)
		text, ok := value.(string)
		switch {
		case !found:
			unit = "1"
		case !ok || text == "":
			return fmt.Errorf("support path %q must be a nonempty string", unitPath)
		default:
			unit = text
		}
	}
	low, err := boundValue(object, minimum)
	if err != nil {
		return err
	}
	high, err := boundValue(object, maximum)
	if err != nil {
		return err
	}
	return Validate(raw, unit, low, high)
}

func boundValue(object map[string]any, bound Bound) (float64, error) {
	if bound.Path == "" {
		return bound.Value, nil
	}
	value, found := lookup(object, bound.Path)
	number, ok := value.(float64)
	if !found || !ok {
		return 0, fmt.Errorf("support path %q must be a number", bound.Path)
	}
	return number, nil
}

func lookup(object map[string]any, path string) (any, bool) {
	var value any = object
	for token := range strings.SplitSeq(strings.TrimPrefix(path, "/"), "/") {
		container, ok := value.(map[string]any)
		if !ok {
			return nil, false
		}
		value, ok = container[token]
		if !ok {
			return nil, false
		}
	}
	return value, true
}
