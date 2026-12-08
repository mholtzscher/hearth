// Package outlook checks the relations of a hearth.dailyoutlook/v1 Entity that
// its JSON Schemas cannot express: unique series keys, each series' quantity
// and scale, and State values checked against the series that support declares.
// The generated dailyoutlookv1 validators call it, so the SDK and Core agree.
package outlook

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"math"
	"slices"
	"time"

	"github.com/mholtzscher/hearth/sdk/entitytypes/quantitykind"
	"github.com/mholtzscher/hearth/sdk/entitytypes/quantityscale"
)

const dateLayout = "2006-01-02"

type quantity struct {
	Unit         string  `json:"unit"`
	QuantityKind string  `json:"quantity_kind"`
	Minimum      float64 `json:"minimum"`
	Maximum      float64 `json:"maximum"`
}

type series struct {
	quantity

	Key    string          `json:"key"`
	Scale  json.RawMessage `json:"scale"`
	Detail *quantity       `json:"detail"`
}

type support struct {
	State struct {
		Series []series `json:"series"`
	} `json:"state"`
}

type period struct {
	Date    string             `json:"date"`
	Values  map[string]float64 `json:"values"`
	Details map[string]float64 `json:"details"`
}

type state struct {
	Periods []period `json:"periods"`
}

// ValidateSupport rejects support whose series repeat a key, pair a unit with a
// quantity kind that quantitykind does not accept, declare a minimum that is
// not below the maximum, or declare a scale that quantityscale rejects for the
// series' unit and range. A detail's unit, kind, and range follow the same rules.
func ValidateSupport(value any) error {
	declared, err := decodeSupport(value)
	if err != nil {
		return err
	}
	seen := make(map[string]struct{}, len(declared.State.Series))
	for _, item := range declared.State.Series {
		if _, repeated := seen[item.Key]; repeated {
			return fmt.Errorf("series %q: key is repeated", item.Key)
		}
		seen[item.Key] = struct{}{}
		if checkErr := item.check(); checkErr != nil {
			return fmt.Errorf("series %q: %w", item.Key, checkErr)
		}
	}
	return nil
}

// ValidateState rejects State whose dates are not real calendar days in
// strictly increasing order, whose values or details name a series that support
// does not declare (or a detail the series does not declare), whose value falls
// outside its series' range, or whose value is fractional when the series'
// scale has kind category.
func ValidateState(supportValue, stateValue any) error {
	declared, err := decodeSupport(supportValue)
	if err != nil {
		return err
	}
	bySeries := make(map[string]declaredSeries, len(declared.State.Series))
	for _, item := range declared.State.Series {
		scale, resolveErr := quantityscale.Resolve(item.Scale, item.Unit)
		if resolveErr != nil {
			return fmt.Errorf("series %q: %w", item.Key, resolveErr)
		}
		bySeries[item.Key] = declaredSeries{series: item, whole: scale.Kind == quantityscale.KindCategory}
	}
	var snapshot state
	if decodeErr := decode(stateValue, &snapshot); decodeErr != nil {
		return fmt.Errorf("decode outlook State: %w", decodeErr)
	}
	previous := ""
	for _, day := range snapshot.Periods {
		if _, parseErr := time.Parse(dateLayout, day.Date); parseErr != nil {
			return fmt.Errorf("period %s: not a calendar date", day.Date)
		}
		if previous != "" && day.Date <= previous {
			return fmt.Errorf("period %s: dates must strictly increase after %s", day.Date, previous)
		}
		previous = day.Date
		if periodErr := day.check(bySeries); periodErr != nil {
			return fmt.Errorf("period %s: %w", day.Date, periodErr)
		}
	}
	return nil
}

// declaredSeries is a series with whether its scale admits only whole levels.
type declaredSeries struct {
	series

	whole bool
}

func (day period) check(bySeries map[string]declaredSeries) error {
	for _, key := range slices.Sorted(maps.Keys(day.Values)) {
		item, known := bySeries[key]
		if !known {
			return fmt.Errorf("series %q is not declared", key)
		}
		value := day.Values[key]
		if err := item.inRange(value); err != nil {
			return fmt.Errorf("series %q: %w", key, err)
		}
		if item.whole && value != math.Trunc(value) {
			return fmt.Errorf("series %q: category value %v is not a whole level", key, value)
		}
	}
	for _, key := range slices.Sorted(maps.Keys(day.Details)) {
		item, known := bySeries[key]
		if !known || item.Detail == nil {
			return fmt.Errorf("series %q declares no detail", key)
		}
		if err := item.Detail.inRange(day.Details[key]); err != nil {
			return fmt.Errorf("series %q detail: %w", key, err)
		}
	}
	return nil
}

func (s series) check() error {
	if err := s.quantity.check(); err != nil {
		return err
	}
	if err := quantityscale.Validate(s.Scale, s.Unit, s.Minimum, s.Maximum); err != nil {
		return err
	}
	if s.Detail == nil {
		return nil
	}
	if err := s.Detail.check(); err != nil {
		return fmt.Errorf("detail: %w", err)
	}
	return nil
}

func (q quantity) check() error {
	if err := quantitykind.Validate(q.QuantityKind, q.Unit); err != nil {
		return err
	}
	if q.Minimum >= q.Maximum {
		return fmt.Errorf("minimum %v must be below maximum %v", q.Minimum, q.Maximum)
	}
	return nil
}

func (q quantity) inRange(value float64) error {
	if value < q.Minimum || value > q.Maximum {
		return fmt.Errorf("value %v is outside %v to %v", value, q.Minimum, q.Maximum)
	}
	return nil
}

func decodeSupport(value any) (support, error) {
	var declared support
	if err := decode(value, &declared); err != nil {
		return support{}, fmt.Errorf("decode outlook support: %w", err)
	}
	if len(declared.State.Series) == 0 {
		return support{}, errors.New("outlook support declares no series")
	}
	return declared, nil
}

func decode(value, into any) error {
	raw, err := json.Marshal(value)
	if err != nil {
		return err
	}
	return json.Unmarshal(raw, into)
}
