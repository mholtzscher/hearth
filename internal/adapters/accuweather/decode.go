package accuweather

import (
	"encoding/json"
	"errors"
	"math"
	"regexp"
	"time"
	"unicode/utf8"
)

const (
	dateLayout        = "2006-01-02"
	maxCategoryLength = 128
)

var (
	errInvalidResponse = errors.New("invalid response")
	errNoAllergyData   = errors.New("no allergy data")
	locationKeyPattern = regexp.MustCompile(`^[A-Za-z0-9_-]{1,64}$`)
)

func decodeLocationKey(body []byte) (string, error) {
	var location struct {
		Key string `json:"Key"`
	}
	if json.Unmarshal(body, &location) != nil || !locationKeyPattern.MatchString(location.Key) {
		return "", errInvalidResponse
	}
	return location.Key, nil
}

type wireAirAndPollen struct {
	Name          string   `json:"Name"`
	Category      *string  `json:"Category"`
	CategoryValue *float64 `json:"CategoryValue"`
	Value         *float64 `json:"Value"`
}

type wireForecast struct {
	DailyForecasts []struct {
		Date         string             `json:"Date"`
		AirAndPollen []wireAirAndPollen `json:"AirAndPollen"`
	} `json:"DailyForecasts"`
}

// decodeForecast drops days before today at the location, then keeps at most
// count days. It rejects a response with no allergy levels at all, which is what
// a plan without forecast details returns.
func decodeForecast(body []byte, name string, received time.Time, count int) (AllergyForecast, error) {
	var wire wireForecast
	if json.Unmarshal(body, &wire) != nil {
		return AllergyForecast{}, errInvalidResponse
	}
	result := AllergyForecast{LocationName: name, RetrievedAt: received.UTC()}
	previous, reported := "", false
	for _, wireDay := range wire.DailyForecasts {
		startsAt, err := time.Parse(time.RFC3339, wireDay.Date)
		if err != nil {
			return AllergyForecast{}, errInvalidResponse
		}
		date, today := startsAt.Format(dateLayout), received.In(startsAt.Location()).Format(dateLayout)
		if previous != "" && date <= previous {
			return AllergyForecast{}, errInvalidResponse
		}
		previous = date
		if date < today || len(result.Days) == count {
			continue
		}
		result.startsToday = result.startsToday || (len(result.Days) == 0 && date == today)
		day := AllergyDay{Date: date, Levels: decodeLevels(wireDay.AirAndPollen)}
		reported = reported || len(day.Levels) > 0
		result.Days = append(result.Days, day)
	}
	if len(result.Days) == 0 {
		return AllergyForecast{}, errInvalidResponse
	}
	if !reported {
		return AllergyForecast{}, errNoAllergyData
	}
	return result, nil
}

// decodeLevels keeps valid catalog items and ignores others, such as UVIndex.
func decodeLevels(entries []wireAirAndPollen) map[string]Level {
	catalog := items()
	levels := make(map[string]Level)
	for _, entry := range entries {
		for _, i := range catalog {
			if entry.Name != i.provider {
				continue
			}
			if level, ok := decodeLevel(entry.Category, entry.CategoryValue, i.maximumLevel()); ok {
				if i.counted {
					level.Count = decodeCount(entry.Value)
				}
				levels[i.field] = level
			}
			break
		}
	}
	return levels
}

// decodeCount accepts a whole, nonnegative count up to maxCount.
func decodeCount(value *float64) *int {
	if value == nil || *value != math.Trunc(*value) || *value < 0 || *value > maxCount {
		return nil
	}
	count := int(*value)
	return &count
}

func decodeLevel(category *string, value *float64, maximum int) (Level, bool) {
	if category == nil || value == nil || *value != math.Trunc(*value) || *value < 1 || *value > float64(maximum) ||
		*category == "" || !utf8.ValidString(*category) || utf8.RuneCountInString(*category) > maxCategoryLength {
		return Level{}, false
	}
	return Level{Level: int(*value), Category: *category}, true
}
